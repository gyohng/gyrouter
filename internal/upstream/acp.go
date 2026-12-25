package upstream

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/effort"
)

// idle is how long an agent nobody asks is kept running. Stopping it also sheds the
// finished sessions of one that does not close them when told to.
const idle = 10 * time.Minute

// stall is how long an agent may take no input, or say nothing at all, before it is held to hang.
var stall = 10 * time.Second

// agent is one long-lived process that speaks the Agent Client Protocol on its stdio:
// JSON-RPC, one message to a line. Every request of its credential is a session in it.
// Codex's app-server frames its messages the same way, and has threads for sessions.
type agent struct {
	cmd    *exec.Cmd
	stop   context.CancelFunc
	said   tail
	images bool   // it takes images in a prompt
	closes string // the method that ends a session, and forgets it where the agent can
	codex  bool   // it is codex app-server
	tools  bool   // it may use its own
	launch string // what it was started with: a credential edited since has another

	write sync.Mutex // one message at a time
	in    io.Writer

	mu       sync.Mutex
	next     int
	answers  map[int]chan rpc    // by the id of a call that waits for one
	sessions map[string]*session // by session or thread: where what it says of one goes
	busy     int
	isSpent  bool        // it takes no more requests: it hangs, or is stopping
	heard    time.Time   // when it last said something
	rest     *time.Timer // stops it once idle
	gone     chan struct{}
}

// rpc is any JSON-RPC message: a call, a notification, or an answer.
type rpc struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitzero"`
	Method  string         `json:"method,omitzero"`
	Params  jsontext.Value `json:"params,omitzero"`
	Result  jsontext.Value `json:"result,omitzero"`
	Error   *rpcError      `json:"error,omitzero"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// opened is what an agent says of a session it has opened: its id, and the models it can
// be set to, which agents offer in one of two ways. Setting one answers with the options
// again, as they are for that model.
type opened struct {
	ID     string `json:"sessionId"`
	Models struct {
		Available []struct {
			ID   string `json:"modelId"`
			Name string `json:"name"`
		} `json:"availableModels"`
	} `json:"models"`
	Options []struct {
		ID       string `json:"id"`
		Category string `json:"category"`
		Options  []struct {
			Value string `json:"value"`
			Name  string `json:"name"`
		} `json:"options"`
	} `json:"configOptions"`
}

// chooser is the option by which an agent has its model chosen, or "".
func (o opened) chooser() string {
	for _, option := range o.Options {
		if option.ID == "model" || option.Category == "model" {
			return option.ID
		}
	}

	return ""
}

// effort is the option an agent has for how much to think, and the value of it nearest to
// what was asked; "" when there is nothing to set. A model whose name ends in a level keeps
// that one.
func (o opened) effort(model, asked string) (id, value string) {
	if _, level := leveled(model); level != "" || asked == "" {
		return "", ""
	}

	for _, option := range o.Options {
		if option.Category != "thought_level" {
			continue
		}

		offered := map[string]string{}
		for _, v := range option.Options {
			offered[v.Value] = v.Value
		}

		_, value := effort.Pick(offered, asked)

		return option.ID, offered[value]
	}

	return "", ""
}

// update is what an agent says while it answers.
type update struct {
	Kind    string `json:"sessionUpdate"`
	Content struct {
		Text string `json:"text"`
	} `json:"content"`
	Title string `json:"title"` // of the tool it reached for
}

var errGone = errors.New("the agent stopped")

// acp asks a credential's agent, in a session of its own.
func (p *Local) acp(
	ctx context.Context, cr *config.Credential, a Ask, emit func(dialect.Event),
) error {
	g, err := p.agent(cr)
	if err != nil {
		return err
	}
	defer g.release()

	f := flatten(a.Request, cr.Tools, false)

	f.images, err = f.shown(cr.Name, g.images, false)
	if err != nil {
		return err
	}

	dir, remove, err := p.scratch(cr)
	if err != nil {
		return err
	}
	defer remove()

	var session opened

	place := map[string]any{"cwd": dir, "mcpServers": []any{}}
	if err := g.call(ctx, "session/new", place, &session); err != nil {
		return err
	}
	defer g.tell(g.closes, map[string]string{"sessionId": session.ID})

	// A session offers its models one way or the other, or answers with the only one it has.
	if len(session.Models.Available) > 0 {
		choose := map[string]any{"sessionId": session.ID, "modelId": a.Model}
		err = g.call(ctx, "session/set_model", choose, &session)
	} else if id := session.chooser(); id != "" {
		choose := map[string]any{"sessionId": session.ID, "configId": id, "value": a.Model}
		err = g.call(ctx, "session/set_config_option", choose, &session)
	}

	if err != nil {
		return fmt.Errorf("%s does not take the model %s: %w", cr.Name, a.Model, err)
	}

	if id, value := session.effort(a.Model, a.Effort); value != "" {
		choose := map[string]any{"sessionId": session.ID, "configId": id, "value": value}
		if err := g.call(ctx, "session/set_config_option", choose, nil); err != nil {
			return fmt.Errorf("%s does not take the effort %s: %w", cr.Name, value, err)
		}
	}

	var (
		found = callsIn(a.Request)
		own   string // the tool of its own the agent reached for
	)

	g.listen(session.ID, func(m rpc) {
		var p struct {
			Update update `json:"update"`
		}
		_ = json.Unmarshal(m.Params, &p)

		switch u := p.Update; u.Kind {
		case "agent_message_chunk":
			for _, e := range found.text(u.Content.Text) {
				emit(e)
			}
		case "agent_thought_chunk":
			emit(dialect.Event{Kind: "thinking", Text: u.Content.Text})
		case "tool_call":
			if !g.tools {
				own = u.Title
				go g.notify("session/cancel", map[string]string{"sessionId": session.ID})
			}
		}
	}, a.Heard)

	prompt := []any{map[string]string{"type": "text", "text": f.prompt}}
	for _, m := range f.images {
		prompt = append(prompt, map[string]string{"type": "image", "data": m.Data, "mimeType": m.MIME})
	}

	io.WriteString(a.Told, f.prompt)

	var done struct {
		Stop  string `json:"stopReason"`
		Usage struct {
			Input    int `json:"inputTokens"`
			Output   int `json:"outputTokens"`
			Cached   int `json:"cachedReadTokens"`
			Thinking int `json:"thoughtTokens"`
		} `json:"usage"`
	}

	asked := map[string]any{"sessionId": session.ID, "prompt": prompt}

	err = g.call(ctx, "session/prompt", asked, &done)
	g.unlisten(session.ID)

	if ctx.Err() != nil {
		g.notify("session/cancel", map[string]string{"sessionId": session.ID})
	}

	switch {
	case own != "":
		return fmt.Errorf("%s reached for a tool of its own, %s, and was stopped", cr.Name, own)
	case err != nil:
		return err
	}

	u := done.Usage
	emit(dialect.Event{Kind: "usage", Usage: &dialect.Usage{
		Input: max(u.Input-u.Cached, 0), CacheRead: u.Cached, Output: u.Output, Reasoning: u.Thinking,
	}})

	stops := map[string]string{"max_tokens": "length", "refusal": "refusal"}
	for _, e := range found.end(cmp.Or(stops[done.Stop], "end")) {
		emit(e)
	}

	return nil
}

// offered opens a session only to read which models it could be set to.
func (p *Local) offered(ctx context.Context, cr *config.Credential) ([]Listed, error) {
	g, err := p.agent(cr)
	if err != nil {
		return nil, err
	}
	defer g.release()

	dir, remove, err := p.scratch(cr)
	if err != nil {
		return nil, err
	}
	defer remove()

	var session opened

	place := map[string]any{"cwd": dir, "mcpServers": []any{}}
	if err := g.call(ctx, "session/new", place, &session); err != nil {
		return nil, err
	}
	defer g.tell(g.closes, map[string]string{"sessionId": session.ID})

	var models []Listed
	for _, m := range session.Models.Available {
		models = append(models, Listed{ID: m.ID, Name: m.Name})
	}

	for _, o := range session.Options {
		if len(session.Models.Available) > 0 || o.ID != session.chooser() {
			continue
		}

		for _, v := range o.Options {
			models = append(models, Listed{ID: v.Value, Name: v.Name})
		}
	}

	if len(models) == 0 {
		return nil, listless(cr)
	}

	return models, nil
}

// starting holds a credential's agent to one start at a time, while those of others go on.
func (p *Local) starting(credential string) (done func()) {
	mu, _ := p.starts.LoadOrStore(credential, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()

	return mu.(*sync.Mutex).Unlock
}

// agent returns the credential's running agent, starting one when there is none.
func (p *Local) agent(cr *config.Credential) (*agent, error) {
	defer p.starting(cr.ID)()

	p.mu.Lock()
	g := p.agents[cr.ID]
	p.mu.Unlock()

	// An agent started from settings since changed is left to finish and rest.
	if g != nil && g.launch == p.launch(cr) && g.hold() {
		return g, nil
	}

	g, err := p.startAgent(cr)
	if err != nil {
		return nil, err
	}
	g.hold()

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.agents == nil {
		p.agents = map[string]*agent{}
	}

	p.agents[cr.ID] = g

	return g, nil
}

// LetGo has the next request start its credential's agent anew: a running one keeps the login
// it began with. What it is serving goes on.
func (p *Local) LetGo(credential string) {
	defer p.starting(credential)()

	p.mu.Lock()
	defer p.mu.Unlock()

	delete(p.agents, credential)
	delete(p.silent, credential)
}

func (p *Local) startAgent(cr *config.Credential) (*agent, error) {
	if err := p.silence(cr); err != nil {
		return nil, err
	}

	dir, remove, err := p.scratch(cr)
	if err != nil {
		return nil, err
	}

	ctx, stop := context.WithCancel(context.Background())
	context.AfterFunc(ctx, remove)

	g := &agent{
		codex: cr.Driver == "codex", tools: cr.Tools, launch: p.launch(cr), stop: stop,
		answers: map[int]chan rpc{}, sessions: map[string]*session{}, gone: make(chan struct{}),
	}
	g.rest = time.AfterFunc(idle, g.retire)

	if !cr.Tools {
		cr, err = stripped(*cr, dir)
		if err != nil {
			stop()
			return nil, err
		}
	}

	argv := strings.Fields(cr.Command)

	switch {
	case g.codex:
		argv = append(argv, p.codexArgs(cr, dir)...)
	case p.optsOut() && nameOf(cr) == "agy":
		argv = append(argv, "--disable-telemetry") // which only `agy acp` has
	}

	g.cmd, err = p.command(ctx, cr, dir, argv)
	if err != nil {
		stop()
		return nil, err
	}

	g.cmd.Stderr = &g.said
	g.in, _ = g.cmd.StdinPipe()
	out, _ := g.cmd.StdoutPipe()

	if err := g.cmd.Start(); err != nil {
		stop()
		return nil, err
	}

	go g.read(out)

	var hello struct {
		Capabilities struct {
			Prompt struct {
				Image bool `json:"image"`
			} `json:"promptCapabilities"`
			Session struct {
				Delete jsontext.Value `json:"delete"`
			} `json:"sessionCapabilities"`
		} `json:"agentCapabilities"`
	}

	first, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	version := map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}
	if g.codex {
		version = map[string]any{"clientInfo": map[string]string{"name": "gyrouter", "version": "1"}}
	}

	if err := g.call(first, "initialize", version, &hello); err != nil {
		stop()
		<-g.gone

		switch said := strings.TrimSpace(string(g.said.kept)); {
		case said != "" && (errors.Is(err, errGone) || errors.Is(err, context.DeadlineExceeded)):
			return nil, fmt.Errorf("%s: %s", cr.Name, said)
		case errors.Is(err, errGone):
			err = errors.New("it stopped before it began, as a command does that is no agent.")
		case errors.Is(err, context.DeadlineExceeded):
			err = errors.New("it said nothing for a minute, as a command does that is no agent.")
		}

		return nil, errors.New(g.said.failure(cr.Name, err))
	}

	g.images = hello.Capabilities.Prompt.Image || g.codex

	g.closes = "session/close"
	if hello.Capabilities.Session.Delete != nil {
		g.closes = "session/delete"
	}

	if g.codex {
		g.notify("initialized", nil)
	}

	return g, nil
}

// launch is what an agent is started from.
func (p *Local) launch(cr *config.Credential) string {
	return fmt.Sprint(cr.Command, cr.Env, cr.Dir, cr.Driver, cr.Sandbox, cr.Image, cr.Tools,
		p.optsOut())
}

// hold and release count the requests an agent is serving: it rests only when there are
// none. One that is spent is not held.
func (g *agent) hold() bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.isSpent {
		return false
	}

	g.busy++
	g.rest.Stop()

	return true
}

// end stops an agent at once, whatever it is serving.
func (g *agent) end() {
	g.mu.Lock()
	g.isSpent = true
	g.mu.Unlock()

	g.stop()
}

// retire stops an agent that nobody has asked for a while.
func (g *agent) retire() {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.busy == 0 {
		g.isSpent = true
		g.stop()
	}
}

func (g *agent) release() {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.busy--; g.busy == 0 {
		g.rest.Reset(idle)
	}
}

// read takes in what the agent says until it stops, and then tells everyone waiting.
func (g *agent) read(out io.Reader) {
	lines := bufio.NewReaderSize(out, 64<<10)

	for {
		line, err := lines.ReadBytes('\n')

		g.mu.Lock()
		g.heard, g.isSpent = time.Now(), g.isSpent || err != nil
		g.mu.Unlock()

		var m rpc
		if json.Unmarshal(line, &m) == nil {
			g.take(m)
		}

		if err != nil {
			break
		}
	}

	_ = g.cmd.Wait()
	reap(g.cmd)
	g.stop()

	g.mu.Lock()
	defer g.mu.Unlock()

	for _, ch := range g.answers {
		close(ch)
	}
	g.answers = nil

	close(g.gone)
}

func (g *agent) take(m rpc) {
	var of struct {
		Session string `json:"sessionId"`
		Thread  string `json:"threadId"`
	}
	_ = json.Unmarshal(m.Params, &of)

	switch {
	case m.Method != "" && m.ID == nil:
		g.mu.Lock()
		s := g.sessions[cmp.Or(of.Session, of.Thread)]
		g.mu.Unlock()

		if s != nil {
			s.tell(m)
		}

	case m.Method == "session/request_permission" && g.tools:
		go g.send(rpc{ID: m.ID, Result: allowed(m.Params)})

	// The agent asks for something of ours — a permission, a file, a terminal. It gets none.
	case m.Method != "" && m.ID != nil:
		// Not from here, where what it says is read: it may have to be read for it to take more in.
		go g.send(rpc{ID: m.ID, Error: &rpcError{Code: -32601, Message: "this client grants nothing"}})

	case m.ID != nil:
		id, _ := strconv.Atoi(string(m.ID))

		g.mu.Lock()
		ch := g.answers[id]
		delete(g.answers, id)
		g.mu.Unlock()

		if ch != nil {
			ch <- m
		}
	}
}

// allowed answers an agent that asks whether it may use a tool: this once, where it offers that.
func allowed(params jsontext.Value) jsontext.Value {
	var asked struct {
		Options []struct {
			ID   string `json:"optionId"`
			Kind string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(params, &asked)

	var chosen string
	for _, o := range asked.Options {
		if o.Kind == "allow_once" || o.Kind == "allow_always" && chosen == "" {
			chosen = o.ID
		}
	}

	answer, _ := json.Marshal(map[string]any{
		"outcome": map[string]string{"outcome": "selected", "optionId": chosen},
	})

	return answer
}

// session is where what the agent says of one goes.
type session struct {
	mu   sync.Mutex
	told func(rpc) // nil once nobody listens
}

func (s *session) tell(m rpc) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.told != nil {
		s.told(m)
	}
}

// listen sends what the agent says of a session to told and a copy of it to heard.
func (g *agent) listen(id string, told func(rpc), heard io.Writer) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.sessions[id] = &session{told: func(m rpc) {
		heard.Write(append(m.Params, '\n'))
		told(m)
	}}
}

// unlisten ends that, and waits for what is being told: the client it goes to may be gone
// right after.
func (g *agent) unlisten(id string) {
	g.mu.Lock()
	s := g.sessions[id]
	delete(g.sessions, id)
	g.mu.Unlock()

	s.mu.Lock()
	s.told = nil
	s.mu.Unlock()
}

func (g *agent) send(m rpc) {
	m.JSONRPC = "2.0"
	line, _ := json.Marshal(m)

	g.write.Lock()
	defer g.write.Unlock()

	hung := time.AfterFunc(stall, g.end) // which ends the write too
	defer hung.Stop()

	g.in.Write(append(line, '\n'))
}

func (g *agent) notify(method string, params any) {
	p, _ := json.Marshal(params)
	g.send(rpc{Method: method, Params: p})
}

// tell asks the agent for what needs no answer: it may well not know how.
func (g *agent) tell(method string, params any) {
	g.mu.Lock()
	g.next++
	id := g.next
	g.mu.Unlock()

	p, _ := json.Marshal(params)
	g.send(rpc{ID: jsontext.Value(strconv.Itoa(id)), Method: method, Params: p})
}

// call asks the agent and waits for its answer, read into result when one is wanted.
func (g *agent) call(ctx context.Context, method string, params, result any) error {
	g.mu.Lock()

	if g.answers == nil {
		g.mu.Unlock()
		return errGone
	}

	g.next++
	id, ch, asked := g.next, make(chan rpc, 1), time.Now()
	g.answers[id] = ch
	g.mu.Unlock()

	p, _ := json.Marshal(params)
	g.send(rpc{ID: jsontext.Value(strconv.Itoa(id)), Method: method, Params: p})

	select {
	case m, ok := <-ch:
		switch {
		case !ok:
			return errGone
		case m.Error != nil:
			return errors.New(m.Error.Message)
		case result != nil:
			return json.Unmarshal(m.Result, result)
		}

		return nil

	case <-ctx.Done():
		g.mu.Lock()
		delete(g.answers, id)
		// The next request gets a new agent. Whatever else this one is asked may yet be answered.
		g.isSpent = g.isSpent || g.heard.Before(asked) && time.Since(asked) > stall
		g.mu.Unlock()

		return ctx.Err()
	}
}

// Stop ends every agent: gyrouter is closing, or a credential changed under one.
func (p *Local) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()

	for id, g := range p.agents {
		g.stop()
		delete(p.agents, id)
	}
}
