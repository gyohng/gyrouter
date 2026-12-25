package upstream

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

// fakeAgent speaks the Agent Client Protocol on its stdio.
func fakeAgent(mode string) {
	if mode == "quits" {
		os.Exit(0)
	}

	for mode == "slow" {
		time.Sleep(5 * time.Millisecond)

		if _, err := os.Stat(os.Getenv("GO")); err == nil {
			mode = "say"
		}
	}

	if mode == "dies" {
		fmt.Fprintln(os.Stderr, "not signed in")
		os.Exit(1)
	}

	var (
		in     = bufio.NewReader(os.Stdin)
		models = map[string]string{}
		count  int
	)

	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}

		var m rpc
		_ = json.Unmarshal(line, &m)

		var p struct {
			Session string `json:"sessionId"`
			Model   string `json:"modelId"`
			Config  string `json:"configId"`
			Value   string `json:"value"`
		}
		_ = json.Unmarshal(m.Params, &p)

		answer := func(format string, a ...any) {
			result := fmt.Sprintf(format, a...)
			fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", m.ID, result)
		}

		update := func(format string, a ...any) {
			fmt.Printf(`{"jsonrpc":"2.0","method":"session/update",`+
				`"params":{"sessionId":%q,"update":%s}}`+"\n", p.Session, fmt.Sprintf(format, a...))
		}

		switch m.Method {
		case "initialize":
			answer(`{"protocolVersion":1,"agentCapabilities":{"promptCapabilities":{"image":%t}}}`,
				mode == "sees")

		case "session/new":
			if mode == "agy" && !strings.HasSuffix(strings.Join(os.Args[1:], " "),
				"acp --agent plain --disable-telemetry") {
				os.Exit(1)
			}

			if count++; len(models) > 0 {
				fmt.Printf(`{"jsonrpc":"2.0","id":%s,"error":{"code":1,"message":"one is open"}}`+"\n", m.ID)
				continue
			}

			id := fmt.Sprintf("s%d", count)
			models[id] = ""

			if mode == "single" {
				answer(`{"sessionId":%q}`, id)
				continue
			}

			if mode == "options" {
				answer(`{"sessionId":%q,"configOptions":[{"id":"model"}]}`, id)
				continue
			}

			answer(`{"sessionId":%q,"models":{"availableModels":[{"modelId":"m-1"}]}}`, id)

		case "session/close":
			delete(models, p.Session)

		case "session/set_model", "session/set_config_option":
			if mode == "picky" || mode == "single" {
				fmt.Printf(`{"jsonrpc":"2.0","id":%s,"error":{"code":1,"message":"no"}}`+"\n", m.ID)
				continue
			}

			if p.Config == "effort" {
				models[p.Session] += " thinking " + p.Value
				answer(`{}`)

				continue
			}

			models[p.Session] = p.Model + p.Value

			if mode == "options" {
				answer(`{"configOptions":[{"id":"model"},{"id":"effort","category":"thought_level",` +
					`"options":[{"value":"low"},{"value":"high"},{"value":"default"}]}]}`)
				continue
			}

			answer(`{}`)

			// The first of them hangs once it is asked: it reads nothing more, and says nothing.
			if _, err := os.Stat(os.Getenv("GO")); mode == "hangs" && err != nil {
				os.WriteFile(os.Getenv("GO"), nil, 0o600)
				time.Sleep(time.Minute)
			}

		case "session/prompt":
			if mode == "tool" {
				update(`{"sessionUpdate":"tool_call","title":"Run ls"}`)
				in.ReadBytes('\n') // session/cancel
				answer(`{"stopReason":"cancelled"}`)

				continue
			}

			chunk := func(kind, format string, a ...any) {
				update(`{"sessionUpdate":%q,"content":{"type":"text","text":%q}}`,
					kind, fmt.Sprintf(format, a...))
			}

			// It asks for a permission, and goes on only once refused.
			fmt.Println(`{"jsonrpc":"2.0","id":"ask-1","method":"session/request_permission"}`)

			said, _ := in.ReadBytes('\n')
			if !strings.Contains(string(said), "-32601") {
				chunk("agent_message_chunk", "Granted. ")
			}

			chunk("agent_thought_chunk", "Thinking.")
			chunk("agent_message_chunk", "Hello from %s, ", p.Session)
			chunk("agent_message_chunk", "model %s.", models[p.Session])

			answer(`{"stopReason":"end_turn","usage":{"inputTokens":120,"outputTokens":7,` +
				`"cachedReadTokens":20,"thoughtTokens":3}}`)
		}
	}
}

// Only as an agent can agy be kept from reporting on its use.
func TestAgyOptedOut(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	t.Cleanup(p.Stop)

	cr := &config.Credential{ID: "c1", Name: "Agy", Method: "cli", Driver: "agy",
		Command: os.Args[0], Env: "GY_FAKE=agy"}

	got, err := asked(t, p, cr, hello, "")
	if err != nil || !strings.Contains(got, "Hello from s1") {
		t.Errorf("got %q, %v; want the agent's answer", got, err)
	}

	models, err := p.Models(t.Context(), cr)
	if err != nil || len(models) != 1 || models[0].ID != "m-1" || len(models[0].Efforts) == 0 {
		t.Errorf("models = %+v, %v; want the agent's, with agy's efforts", models, err)
	}
}

func TestACPEdited(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	t.Cleanup(p.Stop)

	cr := &config.Credential{ID: "c1", Name: "Agent", Method: "acp", Command: os.Args[0],
		Env: "GY_FAKE=say"}

	edits := []func(){
		func() {},
		func() { cr.Env += "\nACCOUNT=other" },
		func() { cr.Image = "newer" },
	}
	for i, edit := range edits {
		edit()

		got, err := asked(t, p, cr, hello, "")
		if err != nil || !strings.Contains(got, "Hello from s1") {
			t.Errorf("after edit %d: %q, %v; want a fresh agent", i, got, err)
		}
	}
}

// An agent that is slow to start holds up nobody else's.
func TestSlowAgent(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	t.Cleanup(p.Stop)

	ready := filepath.Join(t.TempDir(), "ready")
	slow := &config.Credential{ID: "c1", Method: "acp", Command: os.Args[0],
		Env: "GY_FAKE=slow\nGO=" + ready}
	quick := &config.Credential{ID: "c2", Method: "acp", Command: os.Args[0], Env: "GY_FAKE=say"}

	var wg sync.WaitGroup
	wg.Go(func() {
		if g, err := p.agent(slow); err != nil {
			t.Error(err)
		} else {
			g.release()
		}
	})

	time.Sleep(50 * time.Millisecond)

	if _, err := asked(t, p, quick, hello, ""); err != nil {
		t.Error(err)
	}

	if err := os.WriteFile(ready, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
}

// An agent that hangs is given up, and the next request gets another.
func TestHungAgent(t *testing.T) {
	stall = 100 * time.Millisecond
	t.Cleanup(func() { stall = 10 * time.Second })

	// More than a pipe holds is not even sent.
	for _, said := range []string{"hi", strings.Repeat("hi ", 100_000)} {
		p := &Local{Dir: t.TempDir()}
		t.Cleanup(p.Stop)

		cr := &config.Credential{ID: "c1", Name: "Agent", Method: "acp", Command: os.Args[0],
			Env: "GY_FAKE=hangs\nGO=" + filepath.Join(t.TempDir(), "hung")}
		body := fmt.Sprintf(`{"model":"m","messages":[{"role":"user","content":%q}]}`, said)

		a := Ask{Request: parse(t, body), Model: "m-1", Told: io.Discard, Heard: io.Discard}
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		began := time.Now()

		if err := p.Run(ctx, cr, a, func(dialect.Event) {}); err == nil {
			t.Error("a hung agent answered")
		}
		cancel()

		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%d bytes for a hung agent held the request for %s", len(body), took)
		}

		if got, err := asked(t, p, cr, body, ""); err != nil || !strings.Contains(got, "Hello") {
			t.Errorf("after a hung agent: %q, %v", got, err)
		}
	}
}

// Once unlisten returns nothing more is told, not even what was being said then.
func TestUnlisten(t *testing.T) {
	var (
		g      = &agent{sessions: map[string]*session{}}
		m      = rpc{Method: "session/update", Params: []byte(`{"sessionId":"s"}`)}
		begun  = make(chan bool)
		spoken int
	)

	g.listen("s", func(rpc) {
		begun <- true
		time.Sleep(20 * time.Millisecond)
		spoken++
	}, io.Discard)

	go g.take(m)
	<-begun
	g.unlisten("s")

	if spoken != 1 {
		t.Error("did not wait for what was being told")
	}

	g.take(m) // would wait for ever on begun
}

func TestACPEffort(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	t.Cleanup(p.Stop)

	for _, c := range []struct{ mode, asked, want string }{
		{"options", "", "model m-1."},
		{"options", "high", "model m-1 thinking high."},
		{"options", "minimal", "model m-1 thinking low."},
		{"say", "high", "model m-1."}, // it has no such option
	} {
		cr := &config.Credential{ID: "c1", Name: "Agent", Method: "acp", Command: os.Args[0]}
		cr.Env = "GY_FAKE=" + c.mode

		got, err := asked(t, p, cr, hello, c.asked)
		if err != nil || !strings.Contains(got, `"`+c.want+`"`) {
			t.Errorf("%s asked for %q: got %s %v", c.mode, c.asked, got, err)
		}
	}

	pinned := opened{}
	_ = json.Unmarshal([]byte(`{"configOptions":[{"id":"effort","category":"thought_level",`+
		`"options":[{"value":"high"}]}]}`), &pinned)

	if _, value := pinned.effort("gemini-helium-low", "high"); value != "" {
		t.Errorf("a model of a level is set to %s", value)
	}
}

func TestACP(t *testing.T) {
	said := func(session string) string {
		return "start\nthinking \"Thinking.\"\ntext \"Hello from " + session + ", \"\n" +
			"text \"model m-1.\"\nusage in=100 out=7 read=20 write=0 thought=3\nstop end\n"
	}

	cases := []struct {
		name, mode string
		want       []string // of one request after another, to the one agent
		body       string
		fails      string
		tools      bool
	}{
		{name: "an agent answers, each request in a session of its own", mode: "say",
			want: []string{said("s1"), said("s2")}},
		{name: "a model chosen as a config option", mode: "options", want: []string{said("s1")}},
		{name: "an agent of one model is not asked for another", mode: "single",
			want: []string{strings.Replace(said("s1"), "model m-1.", "model .", 1)}},
		{name: "a model the agent does not have", mode: "picky",
			fails: "does not take the model m-1"},
		{name: "an agent that reaches for a tool of its own is stopped", mode: "tool",
			fails: "reached for a tool of its own, Run ls"},
		{name: "one that may is granted what it asks for", mode: "say", tools: true,
			want: []string{strings.Replace(said("s1"), "start\n", "start\ntext \"Granted. \"\n", 1)}},
		{name: "an agent that will not start says why", mode: "dies",
			fails: "Agent: not signed in"},
		{name: "a command that is no agent", mode: "quits", fails: "stopped before it began"},
		{name: "an image it is only linked to is not seen", mode: "sees",
			body: `{"model":"m","messages":[{"role":"user","content":[` +
				`{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]}]}`,
			fails: "takes an image as data, not as a link"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &Local{Dir: t.TempDir()}
			t.Cleanup(p.Stop)

			cr := &config.Credential{ID: "c1", Name: "Agent", Method: "acp", Command: os.Args[0]}
			cr.Env, cr.Tools = "GY_FAKE="+c.mode, c.tools

			if c.fails != "" {
				_, err := asked(t, p, cr, cmp.Or(c.body, hello), "")
				if err == nil || !strings.Contains(err.Error(), c.fails) {
					t.Fatalf("err = %v, want it to hold %q", err, c.fails)
				}

				return
			}

			for _, want := range c.want {
				got, err := asked(t, p, cr, hello, "")
				if err != nil {
					t.Fatal(err)
				}

				if got != want {
					t.Errorf("got\n%s\nwant\n%s", got, want)
				}
			}
		})
	}
}
