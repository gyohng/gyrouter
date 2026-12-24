package upstream

import (
	"bufio"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/gyohng/gyrouter/internal/config"
)

// fakeCodex speaks codex app-server on its stdio, a turn at a time.
func fakeCodex(mode string) {
	in, isOpen := bufio.NewReader(os.Stdin), false

	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}

		var m rpc
		_ = json.Unmarshal(line, &m)

		var p struct {
			Model  string `json:"model"`
			Effort string `json:"effort"`
		}
		_ = json.Unmarshal(m.Params, &p)

		answer := func(result string) {
			fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", m.ID, result)
		}

		say := func(method, format string, a ...any) {
			params := fmt.Sprintf(format, a...)
			fmt.Printf(`{"jsonrpc":"2.0","method":%q,"params":%s}`+"\n", method, params)
		}

		item := func(kind, id, phase string) {
			say("item/started", `{"threadId":"t1","turnId":"u1",`+
				`"item":{"type":%q,"id":%q,"phase":%q}}`, kind, id, phase)
		}

		delta := func(method, id, text string) {
			say(method, `{"threadId":"t1","turnId":"u1","itemId":%q,"delta":%q}`, id, text)
		}

		ended := func(status, failure string) {
			say("turn/completed", `{"threadId":"t1","turn":{"id":"u1","status":%q,"error":%s}}`,
				status, failure)
		}

		switch m.Method {
		case "initialize":
			answer(`{"userAgent":"fake"}`)

		case "account/rateLimits/read":
			answer(`{"rateLimits":{"primary":{"usedPercent":7}}}`)

		case "model/list":
			answer(`{"data":[{"model":"m-1","displayName":"M 1","supportedReasoningEfforts":` +
				`[{"reasoningEffort":"low"},{"reasoningEffort":"high"},{"reasoningEffort":"ultra"}]},` +
				`{"model":"m-old","hidden":true}]}`)

		case "thread/start":
			if !isOpen { // it has no more to say while the last one is left with it
				answer(`{"thread":{"id":"t1"}}`)
			}

			isOpen = true

		case "thread/unsubscribe":
			isOpen = false

		case "turn/start":
			answer(`{"turn":{"id":"u1"}}`)

			switch mode {
			case "codex-tool":
				item("commandExecution", "x1", "")
				in.ReadBytes('\n') // turn/interrupt
				ended("interrupted", "null")

				continue

			case "codex-spent":
				ended("failed", `{"message":"You've hit your usage limit."}`)
				continue
			}

			item("agentMessage", "c1", "commentary")
			delta("item/agentMessage/delta", "c1", "Looking.")
			item("reasoning", "r1", "")
			delta("item/reasoning/summaryTextDelta", "r1", "Thinking.")
			item("agentMessage", "a1", "final_answer")
			delta("item/agentMessage/delta", "a1", "Hello ")
			delta("item/agentMessage/delta", "a1", "at "+p.Effort+".")
			say("thread/tokenUsage/updated", `{"threadId":"t1","turnId":"u1","tokenUsage":`+
				`{"last":{"inputTokens":120,"cachedInputTokens":20,"outputTokens":7,`+
				`"reasoningOutputTokens":3}}}`)
			ended("completed", "null")
		}
	}
}

func TestAppServer(t *testing.T) {
	cases := []struct {
		name, mode string
		want       string
		fails      string
	}{
		{name: "an answer as it is written, what it says on the way as thinking", mode: "codex",
			want: "start\nthinking \"Looking.\"\nthinking \"Thinking.\"\ntext \"Hello \"\n" +
				"text \"at high.\"\nusage in=100 out=7 read=20 write=0 thought=3\nstop end\n"},
		{name: "codex reaching for a tool of its own is stopped", mode: "codex-tool",
			fails: "reached for a tool of its own, commandExecution"},
		{name: "a failed turn says why", mode: "codex-spent", fails: "hit your usage limit"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &Local{Dir: t.TempDir()}
			t.Cleanup(p.Stop)

			cr := &config.Credential{
				ID: "c1", Name: "Codex", Method: "acp", Driver: "codex", Command: os.Args[0],
				Env: "GY_FAKE=" + c.mode,
			}

			asked(t, p, cr, hello, "high") // each has a thread of its own, let go of after

			got, err := asked(t, p, cr, hello, "high")

			switch {
			case c.fails != "" && (err == nil || !strings.Contains(err.Error(), c.fails)):
				t.Fatalf("err = %v, want it to hold %q", err, c.fails)
			case c.fails == "" && err != nil:
				t.Fatal(err)
			case got != c.want && c.fails == "":
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestCodexLimits(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	t.Cleanup(p.Stop)

	for _, method := range []string{"cli", "acp"} {
		cr := &config.Credential{
			ID: method, Name: "codex", Method: method, Driver: "codex", Command: os.Args[0],
			Env: "GY_FAKE=codex",
		}

		got, err := p.CodexLimits(t.Context(), cr)
		if err != nil || !strings.Contains(string(got), `"usedPercent":7`) {
			t.Errorf("%s: %s, %v", method, got, err)
		}
	}
}

func TestAppServerModels(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	t.Cleanup(p.Stop)

	for _, method := range []string{"cli", "acp"} {
		cr := &config.Credential{
			ID: method, Method: method, Driver: "codex", Command: os.Args[0], Env: "GY_FAKE=codex",
		}

		models, err := p.Models(t.Context(), cr)
		if err != nil {
			t.Fatal(err)
		}

		if len(models) != 1 || models[0].ID != "m-1" || fmt.Sprint(models[0].Efforts) != "[low high]" {
			t.Errorf("%s: models = %v", method, models)
		}
	}
}

// A login made in a credential's terminal is one the app-server beside it has to be started for.
func TestLetGo(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	t.Cleanup(p.Stop)

	cr := &config.Credential{
		ID: "c1", Method: "cli", Driver: "codex", Command: os.Args[0], Env: "GY_FAKE=codex",
	}

	var used []*agent
	for range 3 {
		g, err := p.codex(cr)
		if err != nil {
			t.Fatal(err)
		}
		defer g.release()

		used = append(used, g)
		if len(used) == 2 {
			p.LetGo(cr.ID)
		}
	}

	if used[0] != used[1] || used[1] == used[2] {
		t.Error("want the same agent until it is let go of, and then another")
	}
}
