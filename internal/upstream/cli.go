package upstream

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

// driver is how one vendor's CLI is run for a single answer: what to start it with, what
// to hand it, and how to read a line it prints.
type driver struct {
	system bool     // it has a place for a system prompt
	images bool     // and takes images
	levels []string // the reasoning efforts it knows by name
	start  func(t *turn) (args []string, stdin string, err error)
	read   func(t *turn, line []byte) []dialect.Event

	known  []string                  // the models it takes by a lasting alias
	listed func(line string) *Listed // or reads a line of what its `models` prints
}

var drivers = map[string]driver{
	"claude": {
		system: true, images: true, levels: []string{"low", "medium", "high", "xhigh", "max"},
		start: claudeStart, read: enveloped, known: []string{"fable", "opus", "sonnet", "haiku"},
	},
	// Grok Build calls the caller's tools only when told of them in the prompt; told in a
	// system prompt file, it goes by its own.
	"grok": {
		levels: []string{"low", "medium", "high"}, start: grokStart, read: enveloped,
		listed: grokListed,
	},
	"codex": {
		images: true, levels: []string{"minimal", "low", "medium", "high", "xhigh"},
		start: codexStart, read: codexRead,
	},
	"agy": {
		levels: []string{"none", "low", "medium", "high", "xhigh", "max"},
		start:  agyStart, read: agyRead, listed: agyListed,
	},
}

// Models lists what a credential's process offers, where it has a way to say.
func (p *Local) Models(ctx context.Context, cr *config.Credential) ([]Listed, error) {
	switch {
	case cr.Driver == "codex":
		return p.codexModels(ctx, cr)
	case cr.Method == "acp":
		return p.offered(ctx, cr)
	}

	d := drivers[cr.Driver]

	var models []Listed
	for _, id := range d.known {
		models = append(models, Listed{ID: id})
	}

	if p.runsAsAgent(cr) {
		var err error

		models, err = p.offered(ctx, beside(cr, "acp"))
		if err != nil {
			return nil, err
		}
	} else if d.listed != nil {
		out, err := p.Output(ctx, cr, append(strings.Fields(cr.Command), "models")...)
		if err != nil {
			return nil, err
		}

		for line := range strings.Lines(string(out)) {
			if m := d.listed(line); m != nil {
				models = append(models, *m)
			}
		}
	}

	if len(models) == 0 {
		return nil, listless(cr)
	}

	for i := range models {
		models[i].Efforts = d.levels
	}

	return models, nil
}

func listless(cr *config.Credential) error {
	return fmt.Errorf("%s lists no models: name the one to ask for by hand", cr.Name)
}

// agyListed reads a line of `agy models`: an id and a name, a tab between.
func agyListed(line string) *Listed {
	id, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
	if !ok {
		return nil
	}

	return &Listed{ID: id, Name: name}
}

// grokListed reads a line of `grok models`: a bulleted list, the default starred.
func grokListed(line string) *Listed {
	f := strings.Fields(line)
	if len(f) < 2 || (f[0] != "*" && f[0] != "-") {
		return nil
	}

	return &Listed{ID: f[1]}
}

// turn is one request on its way through a CLI.
type turn struct {
	local *Local
	cr    *config.Credential
	ask   Ask
	flat  flat
	dir   string // the scratch directory it runs in

	inner  dialect.Reader  // claude, grok: reads the stream inside their envelope
	spoke  bool            // and some of the answer has come
	resets string          // claude: when the window that refused resets, in words
	whole  map[string]bool // codex: the kinds a whole message went out in already
	failed string          // codex: what went wrong last, which it may yet recover from
	ended  bool            // the answer closed, or failed in the CLI's own words
}

// cli runs a CLI once for one answer.
func (p *Local) cli(
	ctx context.Context, cr *config.Credential, a Ask, emit func(dialect.Event),
) error {
	d := drivers[cr.Driver]
	t := &turn{local: p, cr: cr, ask: a, whole: map[string]bool{}}
	t.flat = flatten(a.Request, cr.Tools, d.system)

	images, err := t.flat.shown(cr.Driver, d.images, cr.Driver != "codex")
	if err != nil {
		return err
	}
	t.flat.images = images

	dir, remove, err := p.scratch(cr)
	if err != nil {
		return err
	}
	defer remove()

	t.dir = dir

	args, stdin, err := d.start(t)
	if err != nil {
		return err
	}

	cmd, err := p.command(ctx, cr, dir, append(strings.Fields(cr.Command), args...))
	if err != nil {
		return err
	}

	fmt.Fprintf(a.Told, "$ %s %s\n\n%s\n\n%s\n", cr.Command, strings.Join(args, " "),
		t.flat.system, t.flat.prompt)

	var said tail

	cmd.Stdin, cmd.Stderr = strings.NewReader(stdin), &said

	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return err
	}
	defer reap(cmd)

	found := callsIn(a.Request)

	lines := bufio.NewReaderSize(io.TeeReader(out, a.Heard), 64<<10)

	for {
		line, err := lines.ReadBytes('\n')

		for _, e := range d.read(t, line) {
			switch {
			case t.ended && e.Kind != "usage": // it has said its last word; some say it twice
			case e.Kind == "text":
				for _, e := range found.text(e.Text) {
					emit(e)
				}
			case e.Kind == "stop":
				for _, e := range found.end(e.Stop) {
					emit(e)
				}

				t.ended = true
			case e.Kind == "error":
				emit(e)
				t.ended = true
			default:
				emit(e)
			}
		}

		if err != nil {
			break
		}
	}

	err = cmd.Wait()

	switch {
	case t.ended:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case t.failed != "":
		emit(dialect.Event{Kind: "error", Err: &dialect.Error{Message: t.failed}})
		return nil
	case err != nil:
		return errors.New(said.failure(cr.Driver, err))
	}

	return fmt.Errorf("%s ended without an answer", cr.Driver)
}

// file writes what a CLI wants handed over as a file, into the turn's scratch directory.
func (t *turn) file(name string, data []byte) (string, error) {
	path := filepath.Join(t.dir, name)

	return path, os.WriteFile(path, data, 0o600)
}

func (t *turn) withEffort(args []string, flag ...string) []string {
	if t.ask.Effort == "" {
		return args
	}

	return append(append(args, flag...), t.ask.Effort)
}

// userLine is the one line of stream-json that carries the prompt, and in content blocks
// the images with it.
func (t *turn) userLine(envelope string, images bool) string {
	content := []any{map[string]string{"type": "text", "text": t.flat.prompt}}

	for _, m := range t.flat.images {
		if !images {
			break
		}

		source := map[string]string{"type": "url", "url": m.URL}
		if m.Data != "" {
			source = map[string]string{"type": "base64", "media_type": m.MIME, "data": m.Data}
		}

		content = append(content, map[string]any{"type": "image", "source": source})
	}

	message, _ := json.Marshal(map[string]any{"role": "user", "content": content})

	return fmt.Sprintf(envelope, message) + "\n"
}

func claudeStart(t *turn) ([]string, string, error) {
	system, err := t.file("system.txt", []byte(t.flat.system))

	args := []string{
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--include-partial-messages", "--model", t.ask.Model, "--system-prompt-file", system,
		"--strict-mcp-config", "--setting-sources", "", "--disable-slash-commands",
		"--no-session-persistence", "--permission-mode", "dontAsk",
	}

	if t.cr.Tools {
		args = append(args, "--allowedTools", "Bash,Read,Edit,Write,Glob,Grep,WebFetch,WebSearch")
	} else {
		args = append(args, "--tools", "", "--max-turns", "1")
	}

	return t.withEffort(args, "--effort"), t.userLine(`{"type":"user","message":%s}`, true), err
}

func grokStart(t *turn) ([]string, string, error) {
	prompt, err := t.file("prompt.txt", []byte(t.flat.prompt))
	if err != nil {
		return nil, "", err
	}

	args := []string{
		"--prompt-file", prompt, "--output-format", "streaming-messages-json",
		"--include-partial-messages", "-m", t.ask.Model, "--no-memory",
	}

	if t.cr.Tools {
		args = append(args, "--always-approve")
	} else {
		args = append(args, "--disallowed-tools", grokTools, "--permission-mode", "dontAsk",
			"--disable-web-search", "--no-subagents", "--max-turns", "1")
	}

	return t.withEffort(args, "--reasoning-effort"), "", nil
}

// enveloped reads a line of Claude Code's stream-json, which Grok Build prints too: the
// API's own stream events wrapped one to a line, and a result line to close.
func enveloped(t *turn, line []byte) []dialect.Event {
	var l struct {
		Type  string         `json:"type"`
		Event jsontext.Value `json:"event"`

		Tools []string `json:"tools"` // of the CLI's own, which the system line lists

		IsError  bool     `json:"is_error"`
		Result   string   `json:"result"`
		APIError string   `json:"api_error"`
		Errors   []string `json:"errors"`

		Limit struct {
			Status   string `json:"status"`
			ResetsAt int64  `json:"resetsAt"`
			Windows  map[string]struct {
				Utilization float64 `json:"utilization"`
				ResetsAt    int64   `json:"resetsAt"`
			} `json:"unifiedWindows"`

			// Limits some models have to themselves: the one this request counted toward,
			// and the rest by id.
			Scopes struct {
				Claimed *struct {
					Scope string `json:"usage_scope"`
					scoped
				} `json:"claimed"`
				Others map[string]scoped `json:"others"`
			} `json:"usageScopes"`
		} `json:"rate_limit_info"`
	}

	if json.Unmarshal(line, &l) != nil {
		return nil
	}

	switch l.Type {
	case "system":
		// A CLI that kept a tool could act on this machine for whoever sent the request.
		if len(l.Tools) > 0 && !t.cr.Tools {
			message := "the CLI kept tools of its own: " + strings.Join(l.Tools, ", ")
			return []dialect.Event{{Kind: "error", Err: &dialect.Error{Message: message}}}
		}

	case "stream_event":
		if t.inner == nil {
			t.inner = dialect.For(dialect.Messages).Reader()
		}

		var events []dialect.Event

		// The proof on a thought is good for the conversation the CLI held, not for the
		// one the client holds.
		for _, e := range t.inner.Read(dialect.Frame{Data: l.Event}) {
			switch {
			case e.Kind == "start" || e.Kind == "signature" || e.Kind == "redacted":
			case e.Kind == "call" || e.Kind == "args": // of a tool of its own
			case e.Kind == "stop" && e.Stop == "tool": // whose result it goes on from
				if t.spoke {
					events = append(events, dialect.Event{Kind: "text", Text: "\n\n"})
				}
			default:
				t.spoke = t.spoke || e.Kind == "text"
				events = append(events, e)
			}
		}

		return events

	case "rate_limit_event":
		windows := map[string]Window{}
		for name, w := range l.Limit.Windows {
			windows[name] = Window{Used: w.Utilization, ResetsAt: w.ResetsAt}
		}

		for id, s := range l.Limit.Scopes.Others {
			windows[id] = s.window()
		}

		// The same limit is among the windows then, under a name that does not say whose.
		if c := l.Limit.Scopes.Claimed; c != nil {
			windows[c.Scope] = c.window()
			delete(windows, "seven_day_overage_included")
		}

		t.local.saw(t.cr.ID, windows)

		if l.Limit.Status == "rejected" && l.Limit.ResetsAt > 0 {
			// A moment, not the time left: the message is still read hours later.
			t.resets = " · resets at " + time.Unix(l.Limit.ResetsAt, 0).Format(time.RFC3339)
		}

	case "result":
		if !l.IsError {
			return nil
		}

		message := strings.Join(append(l.Errors, l.Result), "\n")

		return []dialect.Event{{
			Kind: "error", Err: &dialect.Error{Type: l.APIError, Message: message + t.resets},
		}}
	}

	return nil
}

func codexStart(t *turn) ([]string, string, error) {
	args := append([]string{
		"exec", "--json", "--ephemeral", "--skip-git-repo-check", "-s", codexSandbox(t.cr),
		"-m", t.ask.Model,
	}, t.local.codexArgs(t.cr, t.dir)...)

	if t.ask.Effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+t.ask.Effort)
	}

	for i, m := range t.flat.images {
		data, err := base64.StdEncoding.DecodeString(m.Data)
		if err != nil {
			return nil, "", Unfit("codex cannot read an image: " + err.Error())
		}

		ext, _ := mime.ExtensionsByType(m.MIME)
		if len(ext) == 0 {
			ext = []string{".png"}
		}

		path, err := t.file(fmt.Sprintf("image-%d%s", i, ext[0]), data)
		if err != nil {
			return nil, "", err
		}

		args = append(args, "-i", path)
	}

	return append(args, "-"), t.flat.prompt, nil
}

// message gives a whole message, apart from the one of its kind before it.
func (t *turn) message(kind, text string) []dialect.Event {
	if t.whole[kind] {
		text = "\n\n" + text
	}

	t.whole[kind] = true

	return []dialect.Event{{Kind: kind, Text: text}}
}

// codexRead reads a line of codex exec --json: whole messages, no deltas. What it says on
// the way to its answer is thinking.
func codexRead(t *turn, line []byte) []dialect.Event {
	var l struct {
		Type string `json:"type"`
		Item struct {
			Type  string `json:"type"`
			Text  string `json:"text"`
			Phase string `json:"phase"`
		} `json:"item"`
		Usage struct {
			Input     int `json:"input_tokens"`
			Cached    int `json:"cached_input_tokens"`
			Output    int `json:"output_tokens"`
			Reasoning int `json:"reasoning_output_tokens"`
		} `json:"usage"`
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}

	if json.Unmarshal(line, &l) != nil {
		return nil
	}

	switch {
	case l.Type == "item.completed" && l.Item.Type == "agent_message":
		if l.Item.Phase == "commentary" {
			return t.message("thinking", l.Item.Text)
		}

		return t.message("text", l.Item.Text)

	case l.Type == "item.completed" && l.Item.Type == "reasoning":
		return t.message("thinking", l.Item.Text)

	case l.Type == "item.started" && !t.cr.Tools && l.Item.Type != "agent_message" &&
		l.Item.Type != "reasoning":
		message := "codex reached for a tool of its own, " + l.Item.Type
		return []dialect.Event{{Kind: "error", Err: &dialect.Error{Message: message}}}

	case l.Type == "turn.completed":
		u := l.Usage

		return []dialect.Event{
			{Kind: "usage", Usage: &dialect.Usage{
				Input: u.Input - u.Cached, CacheRead: u.Cached, Output: u.Output, Reasoning: u.Reasoning,
			}},
			{Kind: "stop", Stop: "end"},
		}

	case l.Type == "error": // "Reconnecting... 1/5" is one too
		t.failed = l.Message

	case l.Type == "turn.failed":
		return []dialect.Event{{Kind: "error", Err: &dialect.Error{Message: l.Error.Message}}}
	}

	return nil
}

func agyStart(t *turn) ([]string, string, error) {
	args := []string{
		"--input-format", "stream-json", "--output-format", "stream-json", "--model", t.ask.Model,
	}

	if t.cr.Tools {
		args = append(args, "--dangerously-skip-permissions") // nobody is there to ask
	} else {
		if err := agyAgent(t.dir); err != nil {
			return nil, "", err
		}

		args = append(args, "--agent", "plain", "--settings", agyDenies)
	}

	// It refuses an effort beside a model whose name ends in a level.
	if _, level := leveled(t.ask.Model); level == "" {
		args = t.withEffort(args, "--effort")
	}

	// -p takes the prompt as its value; an empty one leaves it to stdin.
	args = append(args, "-p=")

	return args, t.userLine(`{"event":"user","message":%s}`, false), nil
}

// agyRead reads a line of Antigravity's stream-json.
func agyRead(t *turn, line []byte) []dialect.Event {
	type usage struct {
		Input    int `json:"input_tokens"`
		Output   int `json:"output_tokens"`
		Thinking int `json:"thinking_tokens"`
		Cached   int `json:"cache_read_tokens"`
	}

	var l struct {
		Event string `json:"event"`
		Step  struct {
			Type string `json:"step_type"`
			Text string `json:"text_delta"`
			Tool string `json:"tool_name"`
		} `json:"step_update"`
		Result struct {
			Status string `json:"status"`
			Error  string `json:"error"`
			Usage  usage  `json:"usage"`
		} `json:"result"`
	}

	if json.Unmarshal(line, &l) != nil {
		return nil
	}

	switch {
	case l.Event == "step_update" && l.Step.Type == "agent_response" && l.Step.Text != "":
		return []dialect.Event{{Kind: "text", Text: l.Step.Text}}

	case l.Event == "step_update" && l.Step.Type == "tool" && !t.cr.Tools:
		message := "agy reached for a tool of its own, " + l.Step.Tool
		return []dialect.Event{{Kind: "error", Err: &dialect.Error{Message: message}}}

	case l.Event == "result" && l.Result.Status != "SUCCESS":
		return []dialect.Event{{Kind: "error", Err: &dialect.Error{Message: l.Result.Error}}}

	case l.Event == "result":
		u := l.Result.Usage

		return []dialect.Event{
			{Kind: "usage", Usage: &dialect.Usage{
				Input: max(u.Input-u.Cached, 0), CacheRead: u.Cached, Output: u.Output,
				Reasoning: u.Thinking,
			}},
			{Kind: "stop", Stop: "end"},
		}
	}

	return nil
}
