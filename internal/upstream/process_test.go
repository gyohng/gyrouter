package upstream

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

const hello = `{"model":"m","messages":[{"role":"user","content":"Say hello."}]}`

// TestMain lets the test binary stand in for what gyrouter starts: an agent that speaks
// the Agent Client Protocol on its stdio, a program at a terminal, and gyrouter itself
// confining a command.
func TestMain(m *testing.M) {
	switch mode := os.Getenv("GY_FAKE"); {
	case len(os.Args) > 1 && os.Args[1] == "confine":
		fmt.Fprintln(os.Stderr, Confine(os.Args[2:]))
		os.Exit(126)
	case mode == "repl":
		fakeREPL()
	case strings.HasPrefix(mode, "agy") && len(os.Args) == 1:
		fakeAgy(mode)
	case strings.HasPrefix(mode, "codex"):
		fakeCodex(mode)
	case mode != "":
		fakeAgent(mode)
	default:
		os.Exit(m.Run())
	}
}

// fakeREPL answers once a whole prompt has been typed at it, as the model it was started
// on: asked to read a file, with a call to the tool that does.
func fakeREPL() {
	fmt.Print("ready> ")

	model, _ := strings.CutPrefix(os.Args[len(os.Args)-1], "--model=")
	answer := "Hello from " + model + "."

	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		if strings.Contains(in.Text(), "main.go") {
			answer = `<tool_call>{"name": "read_file", "arguments": {"path": "main.go"}}</tool_call>`
		}

		if strings.Contains(in.Text(), "</user>") {
			fmt.Printf("%s\nready> ", answer)
		}
	}
}

// show writes events one to a line, the way the tables below expect them.
func show(events []dialect.Event) string {
	var b strings.Builder

	for _, e := range events {
		switch e.Kind {
		case "text", "thinking", "args":
			fmt.Fprintf(&b, "%s %q\n", e.Kind, e.Text)
		case "call":
			fmt.Fprintf(&b, "call %d %s\n", e.Index, e.Call.Name)
		case "usage":
			u := e.Usage
			fmt.Fprintf(&b, "usage in=%d out=%d read=%d write=%d thought=%d\n",
				u.Input, u.Output, u.CacheRead, u.CacheWrite, u.Reasoning)
		case "stop":
			fmt.Fprintf(&b, "stop %s\n", e.Stop)
		case "error":
			fmt.Fprintf(&b, "error %q\n", e.Err.Message)
		default:
			fmt.Fprintf(&b, "%s\n", e.Kind)
		}
	}

	return b.String()
}

func parse(t *testing.T, body string) *dialect.Request {
	t.Helper()

	r, err := dialect.For(dialect.Chat).Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}

	return r
}

// asked runs one request through a credential and returns what came of it.
func asked(t *testing.T, p *Local, cr *config.Credential, body, effort string) (string, error) {
	t.Helper()

	var events []dialect.Event

	a := Ask{Request: parse(t, body), Model: "m-1", Effort: effort, Told: io.Discard, Heard: io.Discard}
	err := p.Run(t.Context(), cr, a, func(e dialect.Event) { events = append(events, e) })

	return show(events), err
}

func replay(t *testing.T) string {
	t.Helper()

	path, err := filepath.Abs("testdata/replay")
	if err != nil {
		t.Fatal(err)
	}

	return path
}

func TestCLI(t *testing.T) {
	cases := []struct {
		name, driver, env string
		body, effort      string
		want, args, fails string
		tools             bool
	}{
		{
			name: "claude streams what the API streams", driver: "claude", env: "REPLAY=claude.jsonl",
			effort: "high",
			want: `start
usage in=2 out=4 read=0 write=595 thought=0
thinking "A greeting."
text "Hello there"
text ", friend!"
stop end
usage in=2 out=10 read=0 write=595 thought=0
`,
			args: "--model m-1 --system-prompt-file",
		},
		{
			name: "a call written in text is a call", driver: "claude", env: "REPLAY=claude-call.jsonl",
			body: `{"model":"m","tools":[{"type":"function","function":{"name":"read_file"}}],` +
				`"messages":[{"role":"user","content":"Read main.go."}]}`,
			want: `start
usage in=40 out=1 read=0 write=0 thought=0
text "Let me look.\n"
call 0 read_file
args "{\"path\": \"main.go\"}"
stop tool
usage in=40 out=31 read=0 write=0 thought=0
`,
		},
		{
			name: "claude signed out", driver: "claude", env: "REPLAY=claude-signed-out.jsonl\nEXIT=1",
			want: "start\nerror \"Not logged in · Please run /login\"\n",
		},
		{
			name: "claude out of quota says when it resets", driver: "claude",
			env:  "REPLAY=claude-spent.jsonl\nEXIT=1",
			want: "start\nerror \"You've hit your usage limit · resets at",
		},
		{
			name: "grok prints the same envelope", driver: "grok",
			env:  "REPLAY=grok-signed-out.jsonl\nEXIT=1",
			want: "start\nerror \"Not signed in. To authenticate without a browser, run:\\n  grok login",
			args: "-m m-1 --no-memory --disallowed-tools run_terminal_command,",
		},
		{
			name: "a CLI that kept tools of its own is not let answer", driver: "grok",
			env:  "REPLAY=grok-tools.jsonl",
			want: "start\nerror \"the CLI kept tools of its own: run_terminal_command, read_file\"",
		},
		{
			name: "one that may use them goes on from what they said", driver: "claude", tools: true,
			env: "REPLAY=claude-tools.jsonl",
			want: `start
usage in=40 out=1 read=0 write=0 thought=0
text "Let me look."
text "\n\n"
usage in=0 out=31 read=0 write=0 thought=0
usage in=90 out=1 read=0 write=0 thought=0
text "It is empty."
stop end
usage in=0 out=9 read=0 write=0 thought=0
`,
			args: "--permission-mode dontAsk --allowedTools Bash,",
		},
		{
			name: "codex that has a shell all the same is not let answer", driver: "codex",
			env:  "REPLAY=codex-shell.jsonl",
			want: "start\nerror \"codex reached for a tool of its own, command_execution\"",
		},
		{
			name: "or may use it, in the sandbox around it", driver: "codex", tools: true,
			env: "REPLAY=codex-shell.jsonl", want: "start\ntext \"It is empty.\"",
			args: "-s danger-full-access",
		},
		{
			name: "codex answers in whole messages", driver: "codex", env: "REPLAY=codex.jsonl",
			effort: "low",
			want: `start
thinking "A greeting."
thinking "\n\nThinking of a greeting."
text "Hello there, friend!"
usage in=3222 out=9 read=9472 write=0 thought=3
stop end
`,
			args: "-c analytics.enabled=false -c feedback.enabled=false -c web_search=disabled " +
				"-c features={shell_tool=false,",
		},
		{
			name: "codex out of quota", driver: "codex", env: "REPLAY=codex-failed.jsonl\nEXIT=1",
			want: "start\nerror \"You've hit your usage limit. Try again in 2 hours 5 minutes.\"\n",
		},
		{
			name: "codex that lost its connection and found it", driver: "codex",
			env:  "REPLAY=codex-again.jsonl",
			want: "start\ntext \"Hello there, friend!\"",
		},
		{
			name: "or did not", driver: "codex", env: "REPLAY=codex-lost.jsonl\nEXIT=1",
			want: "start\nerror \"Reconnecting... 1/5\"\n",
		},
		{
			name: "agy", driver: "agy", env: "REPLAY=agy.jsonl", effort: "low",
			want: `start
text "Hello there"
text ", friend!\n"
usage in=10114 out=42 read=2000 write=0 thought=26
stop end
`,
			args: "--model m-1 --agent plain --settings " + agyDenies + " --effort low -p=",
		},
		{
			name: "agy with a shell all the same", driver: "agy", env: "REPLAY=agy-shell.jsonl",
			want: "start\nerror \"agy reached for a tool of its own, run_command\"",
		},
		{
			name: "or allowed one", driver: "agy", tools: true, env: "REPLAY=agy-shell.jsonl",
			want: "start\ntext \"It is empty.\"", args: "--dangerously-skip-permissions",
		},
		{
			name: "agy refused", driver: "agy", env: "REPLAY=agy-failed.jsonl\nEXIT=1",
			want: "start\nerror \"Resource has been exhausted (e.g. check quota).\"\n",
		},
		{
			name: "a CLI that dies says why", driver: "codex",
			env:   "REPLAY=replay\nEXIT=3\nSAYS=no such model",
			fails: "no such model",
		},
		{
			name: "images where none are taken", driver: "agy", env: "REPLAY=agy.jsonl",
			body: `{"model":"m","messages":[{"role":"user","content":[
				{"type":"image_url","image_url":{"url":"data:image/png;base64,aGk="}}]}]}`,
			fails: "agy takes no images",
		},
		{
			name: "nor one a tool returned", driver: "agy", env: "REPLAY=agy.jsonl",
			body: `{"model":"m","messages":[{"role":"user","content":"Look."},
				{"role":"assistant","tool_calls":[{"id":"t1","type":"function",
					"function":{"name":"shot","arguments":"{}"}}]},
				{"role":"tool","tool_call_id":"t1","content":[
					{"type":"image_url","image_url":{"url":"data:image/png;base64,aGk="}}]}]}`,
			fails: "agy takes no images",
		},
		{
			name: "an earlier image is shown again, as the process starts afresh", driver: "codex",
			env: "REPLAY=codex.jsonl", body: later(`data:image/png;base64,aGk=`),
			want: "start", args: "image-0.png -",
		},
		{
			name: "and only mentioned to one that takes none", driver: "agy",
			env: "REPLAY=agy.jsonl", body: later(`data:image/png;base64,aGk=`), want: "start",
		},
		{
			name: "or that cannot open it", driver: "codex",
			env: "REPLAY=codex.jsonl", body: later(`https://example.com/a.png`), want: "start",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &Local{Dir: t.TempDir()}
			p.OptOut = func() bool { return c.driver != "agy" } // which is an agent otherwise

			cr := &config.Credential{
				ID: "c1", Method: "cli", Command: replay(t), Driver: c.driver, Env: c.env, Tools: c.tools,
			}

			if c.body == "" {
				c.body = hello
			}

			got, err := asked(t, p, cr, c.body, c.effort)

			if c.fails != "" {
				if err == nil || !strings.Contains(err.Error(), c.fails) {
					t.Fatalf("err = %v, want one that says %q", err, c.fails)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !strings.HasPrefix(got, c.want) || strings.HasSuffix(c.want, "\n") && got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}

			args, _ := os.ReadFile(filepath.Join(p.Home(cr), "args"))
			if !strings.Contains(string(args), c.args) {
				t.Errorf("args = %s, want them to hold %q", args, c.args)
			}
		})
	}
}

// later is a conversation that showed an image and goes on to ask more of it.
func later(image string) string {
	return `{"model":"m","messages":[{"role":"user","content":[` +
		`{"type":"text","text":"What is it?"},` +
		`{"type":"image_url","image_url":{"url":"` + image + `"}}]},` +
		`{"role":"assistant","content":"A cat."},{"role":"user","content":"What colour?"}]}`
}

func TestHome(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	t.Chdir("/")

	p := &Local{Dir: "/data"}

	for dir, want := range map[string]string{
		"": "/data/cli/c1", "/srv/claude": "/srv/claude", "accounts/claude": "/accounts/claude",
		"~": "/home/me", "~/two": "/home/me/two", "~two": "/~two",
	} {
		if got := p.Home(&config.Credential{ID: "c1", Dir: dir}); got != want {
			t.Errorf("%q is %s, want %s", dir, got, want)
		}
	}
}

func TestEnvironment(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "from the operator's own shell")

	p := &Local{Dir: t.TempDir()}
	cr := &config.Credential{
		ID: "c1", Method: "cli", Command: replay(t), Driver: "claude",
		Env: "# made up\nREPLAY=claude.jsonl\nSTATE={dir}/state\n",
	}

	if _, err := asked(t, p, cr, hello, ""); err != nil {
		t.Fatal(err)
	}

	home := filepath.Join(p.Dir, "cli", "c1")
	env, _ := os.ReadFile(filepath.Join(home, "env"))

	for _, want := range []string{
		"HOME=" + home, "STATE=" + home + "/state", "TMPDIR=" + home,
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "GROK_TELEMETRY_ENABLED=0",
	} {
		if !strings.Contains(string(env), want) {
			t.Errorf("the environment lacks %s:\n%s", want, env)
		}
	}

	p.OptOut = func() bool { return false }
	if left := p.Env(cr, home); slices.Contains(left, "DISABLE_TELEMETRY=1") {
		t.Errorf("telemetry is off though nobody opted out: %v", left)
	}

	if strings.Contains(string(env), "ANTHROPIC_API_KEY") {
		t.Error("a key from gyrouter's own environment reached the CLI")
	}

	stdin, _ := os.ReadFile(filepath.Join(home, "stdin"))
	if !strings.Contains(string(stdin), `"text":"Say hello."`) {
		t.Errorf("stdin = %s", stdin)
	}

	if left, _ := os.ReadDir(filepath.Join(home, ownDir)); len(left) != 0 {
		t.Errorf("%d scratch directories were left behind", len(left))
	}

	windows, _ := p.Windows("c1")
	want := map[string]Window{
		"seven_day":    {Used: 0.44, ResetsAt: 1798336800},
		"264d05e766ec": {Used: 1, ResetsAt: 1798336800, IsScoped: true},
	}
	if !maps.Equal(windows, want) {
		t.Errorf("windows = %v", windows)
	}
}

// A limit that is only near says nothing of an error that has another cause.
func TestNearLimit(t *testing.T) {
	near := &turn{local: &Local{}, cr: &config.Credential{ID: "c1"}}
	enveloped(near, []byte(`{"type":"rate_limit_event","rate_limit_info":{`+
		`"status":"allowed_warning","resetsAt":4102444800}}`))

	said := enveloped(near, []byte(`{"type":"result","is_error":true,"result":"Overloaded"}`))
	if got := said[0].Err.Message; strings.Contains(got, "resets") {
		t.Errorf("said %q", got)
	}
}

// What a request to a model with a limit of its own is told.
func TestClaimedLimit(t *testing.T) {
	p := &Local{}
	enveloped(&turn{local: p, cr: &config.Credential{ID: "c1"}}, []byte(`{"type":"rate_limit_event",
		"rate_limit_info":{"status":"rejected","unifiedWindows":{
			"seven_day":{"utilization":0.68,"resetsAt":1798336800},
			"seven_day_overage_included":{"utilization":1,"resetsAt":1798336800}},
		"usageScopes":{"claimed":{"usage_scope":"264d05e766ec","utilization":1,
			"resets_at":1798336800,"at_limit":true},"others":{}}}}`))

	got, _ := p.Windows("c1")
	want := map[string]Window{
		"seven_day":    {Used: 0.68, ResetsAt: 1798336800},
		"264d05e766ec": {Used: 1, ResetsAt: 1798336800, IsScoped: true},
	}
	if !maps.Equal(got, want) {
		t.Errorf("windows = %v", got)
	}
}

func TestCancel(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	cr := &config.Credential{
		ID: "c1", Method: "cli", Command: replay(t), Driver: "claude", Env: "HANG=1",
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	a := Ask{Request: parse(t, hello), Model: "m", Told: io.Discard, Heard: io.Discard}
	go func() { done <- p.Run(ctx, cr, a, func(dialect.Event) {}) }()

	child := filepath.Join(p.Home(cr), "child")
	for range 100 {
		if _, err := os.Stat(child); err == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	cancel()

	select {
	case err := <-done:
		if err != context.Canceled {
			t.Errorf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the run outlived its cancellation")
	}

	text, _ := os.ReadFile(child)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(text)))

	// The CLI's own child is gone with it: the whole group was ended.
	for range 50 {
		if syscall.Kill(pid, 0) != nil {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Errorf("process %d, the CLI's child, is still running", pid)
}

func TestFlatten(t *testing.T) {
	const talk = `{"model":"m","messages":[
		{"role":"system","content":"Be brief."},
		{"role":"user","content":"What is in main.go?"},
		{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function",
			"function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"}}]},
		{"role":"tool","tool_call_id":"c1","content":"package main"},
		{"role":"user","content":"And?"}],
		"tools":[{"type":"function","function":{"name":"read_file","description":"Reads a file.",
			"parameters":{"type":"object","properties":{"path":{"type":"string"}}}}}]}`

	told := `<user>
What is in main.go?
</user>

<assistant>
<tool_call>{"name":"read_file","arguments":{"path":"main.go"}}</tool_call>
</assistant>

<user>
<tool_result name="read_file">
package main
</tool_result>
</user>

<user>
And?
</user>`

	tools := "Be brief.\n\n" + toolless + toolsHead + "\n<tools>\n" +
		`{"name":"read_file","description":"Reads a file.",` +
		`"parameters":{"type":"object","properties":{"path":{"type":"string"}}}}` +
		"\n</tools>\n\n" + transcript

	cases := []struct {
		name, body     string
		ownSystem      bool
		system, prompt string
	}{
		{"one turn goes as it is", hello, true, "", "Say hello."},
		{
			"an agent that keeps its tools is told to answer alone",
			hello, false, "",
			"<system>\n" + alone + "\n\n" + transcript + "\n</system>\n\n<user>\nSay hello.\n</user>",
		},
		{
			"a system prompt without a place of its own goes first",
			`{"model":"m","messages":[{"role":"system","content":"Be brief."},
				{"role":"user","content":"Say hello."}]}`,
			false, "",
			"<system>\n" + alone + "\n\nBe brief.\n\n" + transcript +
				"\n</system>\n\n<user>\nSay hello.\n</user>",
		},
		{"a conversation is told in turns", talk, true, tools, told},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := flatten(parse(t, c.body), false, c.ownSystem)

			if f.system != c.system {
				t.Errorf("system =\n%s\nwant\n%s", f.system, c.system)
			}

			if f.prompt != c.prompt {
				t.Errorf("prompt =\n%s\nwant\n%s", f.prompt, c.prompt)
			}
		})
	}
}

func TestCalls(t *testing.T) {
	ab := []string{"a", "b"}

	cases := []struct {
		name   string
		tools  []string
		pieces []string
		want   string
	}{
		{"plain text passes as it comes", ab, []string{"Hel", "lo."}, "text \"Hel\"\ntext \"lo.\"\nstop end\n"},
		{
			"a call split over pieces", ab,
			[]string{"See <tool", `_call>{"name":"a","argu`, `ments":{"x":1}}</tool_`, "call> done"},
			"text \"See \"\ncall 0 a\nargs \"{\\\"x\\\":1}\"\ntext \" done\"\nstop tool\n",
		},
		{
			"two calls", ab,
			[]string{`<tool_call>{"name":"a","arguments":{}}</tool_call>` +
				`<tool_call>{"name":"b"}</tool_call>`},
			"call 0 a\nargs \"{}\"\ncall 1 b\nargs \"{}\"\nstop tool\n",
		},
		{
			"what only looks like one is text", ab,
			[]string{"a < b and <tool_call>not json</tool_call>", " <tool_ca"},
			"text \"a < b and \"\ntext \"<tool_call>not json</tool_call>\"\ntext \" \"\n" +
				"text \"<tool_ca\"\nstop end\n",
		},
		{
			"an example of a tool nobody declared is text", ab,
			[]string{`<tool_call>{"name":"c"}</tool_call>`},
			"text \"<tool_call>{\\\"name\\\":\\\"c\\\"}</tool_call>\"\nstop end\n",
		},
		{
			"and without tools everything is", nil,
			[]string{"<tool_call>", `{"name":"a"}</tool_call>`},
			"text \"<tool_call>\"\ntext \"{\\\"name\\\":\\\"a\\\"}</tool_call>\"\nstop end\n",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var (
				found  = calls{tools: c.tools}
				events []dialect.Event
			)

			for _, piece := range c.pieces {
				events = append(events, found.text(piece)...)
			}

			if got := show(append(events, found.end("end")...)); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestScript(t *testing.T) {
	const stream = `printf 'data: {"choices":[{"delta":{"content":"Hi"}}]}\n\n` +
		`data: {"choices":[{"delta":{},"finish_reason":"stop"}],` +
		`"usage":{"prompt_tokens":3,"completion_tokens":1}}\n\ndata: [DONE]\n\n'`

	cases := []struct {
		name, command string
		want, fails   string
	}{
		{"what it prints is the answer", `cat > /dev/null; echo Hello; echo there`,
			"start\ntext \"Hello\\n\"\ntext \"there\\n\"\nstop end\n", ""},
		{"it is handed the request", `grep -o '"model":"[^"]*"'`,
			"start\ntext \"\\\"model\\\":\\\"m-1\\\"\\n\"\nstop end\n", ""},
		{"and the effort to answer with", `grep -o '"reasoning_effort":"[^"]*"'`,
			"start\ntext \"\\\"reasoning_effort\\\":\\\"high\\\"\\n\"\nstop end\n", ""},
		{"data lines are a chat stream", stream,
			"start\ntext \"Hi\"\nstop end\nusage in=3 out=1 read=0 write=0 thought=0\n", ""},
		{"a comment may open it", `printf ': PROCESSING\n\n'; ` + stream,
			"start\ntext \"Hi\"\nstop end\nusage in=3 out=1 read=0 write=0 thought=0\n", ""},
		{"text may have data in it", `printf 'kind: ConfigMap\ndata:\n  a: b\n'`,
			"start\ntext \"kind: ConfigMap\\n\"\ntext \"data:\\n\"\ntext \"  a: b\\n\"\nstop end\n", ""},
		{"a failure is told in its own words", `echo "quota exceeded" >&2; exit 2`, "", "quota exceeded"},
		{"a stream cut short is a failure", `printf 'data: {"choices":[{"delta":{"content":"Hi"}}]}\n\n'`,
			"", "stream stopped short"},
		{"silence is no answer", `true`, "", "printed nothing"},
		{"a pipe fails with its first command", `nosuchprogram | cat`, "", "not found"},
		{"a failure may be told as an answer is", `echo the server is down; exit 1`,
			"", "the server is down"},
		{"a whole chat completion", `echo '{"choices":[{"message":{"content":"Hi"},` +
			`"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}'`,
			"start\ntext \"Hi\"\nstop end\nusage in=3 out=1 read=0 write=0 thought=0\n", ""},
		{"an answer that is JSON", `printf '{"choices":["a"],\n"error":"none"}'`,
			"start\ntext \"{\\\"choices\\\":[\\\"a\\\"],\\n\\\"error\\\":\\\"none\\\"}\"\nstop end\n", ""},
		{"an error in place of a completion", `echo '{"error":{"message":"invalid key"}}'`,
			"start\nerror \"invalid key\"\n", ""},
		{"and one that ends badly too", `echo '{"error":{"message":"invalid key"}}'; echo "(22)" >&2; exit 22`,
			"start\nerror \"invalid key\"\n", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &Local{Dir: t.TempDir()}
			cr := &config.Credential{ID: "c1", Method: "script", Command: c.command}

			got, err := asked(t, p, cr, hello, "high")

			switch {
			case c.fails != "" && (err == nil || !strings.Contains(err.Error(), c.fails)):
				t.Errorf("err = %v, want one that says %q", err, c.fails)
			case c.fails == "" && err != nil:
				t.Error(err)
			case c.fails == "" && got != c.want:
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestFind(t *testing.T) {
	shared, own := t.TempDir(), t.TempDir()
	for _, dir := range []string{shared, own} {
		if err := os.WriteFile(filepath.Join(dir, "codex"), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", shared)
	p := &Local{Dir: t.TempDir()}

	got, err := p.find(&config.Credential{ID: "c1", Env: "PATH=" + own}, "codex")
	if err != nil || got != filepath.Join(own, "codex") {
		t.Errorf("found %s, %v; want the credential's own", got, err)
	}
}

func TestCustomTool(t *testing.T) {
	r, err := dialect.For(dialect.Responses).Parse([]byte(`{"model":"m","input":"patch it",` +
		`"tools":[{"type":"custom","name":"apply_patch","description":"Apply a patch."}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if f := flatten(r, false, true); !strings.Contains(f.system, `"input":{"type":"string"}`) {
		t.Errorf("a free-text tool is told without its one argument:\n%s", f.system)
	}
}

func TestUnheard(t *testing.T) {
	p := &Local{Dir: t.TempDir(), OptOut: func() bool { return false }}
	cr := &config.Credential{
		ID: "c1", Name: "agy", Method: "cli", Command: replay(t), Driver: "agy",
		Env: "REPLAY=agy.jsonl",
	}

	cases := []struct{ name, body, fails string }{
		{"sound in the last turn", `{"model":"m","messages":[{"role":"user","content":[` +
			`{"type":"text","text":"What is said?"},` +
			`{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}]}]}`,
			"agy takes no audio"},
		{"sound earlier is history", `{"model":"m","messages":[{"role":"user","content":[` +
			`{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}]},` +
			`{"role":"assistant","content":"It says hello."},{"role":"user","content":"Thanks."}]}`,
			""},
		{"sound then a question about it", `{"model":"m","messages":[{"role":"user","content":[` +
			`{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}]},` +
			`{"role":"user","content":"What is said?"}]}`,
			"agy takes no audio"},
		{"sound, then an instruction", `{"model":"m","messages":[{"role":"user","content":[` +
			`{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}]},` +
			`{"role":"system","content":"Be brief."}]}`,
			"agy takes no audio"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := asked(t, p, cr, c.body, "")

			switch {
			case c.fails == "" && err != nil:
				t.Fatal(err)
			case c.fails != "" && (err == nil || err.Error() != c.fails):
				t.Fatalf("got %q, %v; want %q", got, err, c.fails)
			case c.fails != "" && got != "":
				t.Errorf("an unfit request was begun: %q", got)
			}
		})
	}
}

func TestTextFile(t *testing.T) {
	r := parse(t, `{"model":"m","messages":[{"role":"user","content":[{"type":"file",`+
		`"file":{"file_data":"data:text/csv;base64,YSxiCg==","filename":"t.csv"}}]}]}`)

	if kind := unheard(r); kind != "" {
		t.Errorf("a text file is unheard, as %s", kind)
	}

	if f := flatten(r, false, false); !strings.Contains(f.prompt, "<file name=\"t.csv\">\na,b\n") {
		t.Errorf("the file is not told: %s", f.prompt)
	}
}

func TestUploadedImage(t *testing.T) {
	r, err := dialect.For(dialect.Responses).Parse([]byte(`{"model":"m","input":[` +
		`{"role":"user","content":[{"type":"input_image","file_id":"file-1"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}

	p := &Local{Dir: t.TempDir()}
	for _, cr := range []*config.Credential{
		{ID: "c1", Name: "claude", Method: "cli", Command: replay(t), Driver: "claude",
			Env: "REPLAY=claude.jsonl"},
		{ID: "c2", Name: "script", Method: "script", Command: "cat"},
	} {
		a := Ask{Request: r, Model: "m-1", Told: io.Discard, Heard: io.Discard}

		var unfit Unfit
		if err := p.Run(t.Context(), cr, a, func(dialect.Event) {}); !errors.As(err, &unfit) {
			t.Errorf("%s was handed an image it cannot open: %v", cr.Name, err)
		}
	}
}

func TestScriptHearsAll(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	cr := &config.Credential{ID: "c1", Name: "script", Method: "script", Command: "grep -o audio"}

	got, err := asked(t, p, cr, `{"model":"m","messages":[{"role":"user","content":[`+
		`{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}]}]}`, "")
	if err != nil || !strings.Contains(got, "audio") {
		t.Errorf("a script is not handed the sound: %q, %v", got, err)
	}
}

// agy refuses an effort beside a model that is pinned to a level by its name.
func TestAgyPinned(t *testing.T) {
	args, _, err := agyStart(&turn{
		cr: &config.Credential{}, dir: t.TempDir(), ask: Ask{Model: "gemini-helium-low", Effort: "high"},
	})

	if err != nil || slices.Contains(args, "--effort") {
		t.Errorf("started with %q, %v", args, err)
	}
}
