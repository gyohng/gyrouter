package proxy

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// processWorld is a world whose accounts are CLIs: a stand-in that replays what the real
// ones print.
func processWorld(t *testing.T) *world {
	fake, err := filepath.Abs("../upstream/testdata/replay")
	if err != nil {
		t.Fatal(err)
	}

	w := newWorld(t, func(c *config.Config) {
		for id, env := range map[string]string{
			"codex": "REPLAY=codex.jsonl", "claude": "REPLAY=claude-call.jsonl",
			"claude-out": "REPLAY=claude-signed-out.jsonl\nEXIT=1", "agy": "REPLAY=agy.jsonl",
		} {
			driver, _, _ := strings.Cut(id, "-")

			c.Credentials = append(c.Credentials, config.Credential{
				ID: id, Name: id, Method: "cli", Driver: driver, Command: fake, Env: env,
			})
		}

		model := func(id string, credentials ...string) {
			m := config.Model{ID: id}
			for _, cr := range credentials {
				m.Targets = append(m.Targets, config.Target{Credential: cr, Model: "m"})
			}

			c.Models = append(c.Models, m)
		}

		model("cli/codex", "codex")
		model("cli/claude", "claude")
		model("cli/agy", "agy")
		model("cli/two", "claude-out", "codex")
	})

	w.s.Local = &upstream.Local{Dir: t.TempDir(), OptOut: func() bool { return false }}

	return w
}

func TestProcess(t *testing.T) {
	const (
		hello = "Hello there, friend!, end, 3222 in, 9 out"
		said  = `"messages":[{"role":"user","content":"hi"}]}`
		image = `"messages":[{"role":"user","content":[{"type":"image_url",` +
			`"image_url":{"url":"data:image/png;base64,aGk="}}]}]}`
	)

	cases := []struct {
		name, path, body string
		status           int
		client, heard    string // what a client of that dialect makes of the answer
		holds            string
		by               string // the credential that answered
	}{
		{
			name: "a CLI answers a chat client", path: "/v1/chat/completions",
			body: `{"model":"cli/codex",` + said, status: 200, by: "codex",
			client: dialect.Chat, heard: hello,
		},
		{
			name: "a messages client that streams", path: "/v1/messages",
			body:   `{"model":"cli/codex","max_tokens":9,"stream":true,` + said,
			status: 200, client: dialect.Messages, heard: hello,
		},
		{
			name: "a responses client", path: "/v1/responses",
			body: `{"model":"cli/codex","input":"hi"}`, status: 200,
			client: dialect.Responses, heard: hello,
		},
		{
			name: "a call written in text reaches the client as a call",
			path: "/v1/chat/completions", status: 200,
			body:   `{"model":"cli/claude","tools":[{"type":"function","function":{"name":"read_file"}}],` + said,
			client: dialect.Chat, heard: "Let me look.\n, tool, 40 in, 31 out",
			holds: `"function":{"name":"read_file","arguments":"{\"path\": \"main.go\"}"}`,
		},
		{
			name: "a signed-out account passes the request on", path: "/v1/chat/completions",
			body: `{"model":"cli/two",` + said, status: 200, by: "codex",
			client: dialect.Chat, heard: hello,
		},
		{
			name: "an image where none is taken is the request's fault",
			path: "/v1/chat/completions", body: `{"model":"cli/agy",` + image,
			status: 400, holds: "agy takes no images",
		},
		{
			name: "several answers are more than a process gives",
			path: "/v1/chat/completions", body: `{"model":"cli/codex","n":2,` + said,
			status: 400, holds: "asks for several",
		},
		{
			name: "tokens are counted by estimate", path: "/v1/messages/count_tokens",
			body: `{"model":"cli/codex",` + said, status: 200, holds: `"input_tokens"`,
		},
		{
			name: "a process embeds nothing", path: "/v1/embeddings",
			body: `{"model":"cli/codex","input":"hi"}`, status: 400, holds: "does not serve",
		},
	}

	w := processWorld(t)

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := w.post(c.path, c.body)

			if a.status != c.status {
				t.Fatalf("status = %d, want %d: %s", a.status, c.status, a.body)
			}

			if c.heard != "" {
				if got := heard(t, c.client, a); got != c.heard {
					t.Errorf("heard %q, want %q", got, c.heard)
				}
			}

			if !strings.Contains(a.body, c.holds) {
				t.Errorf("body = %s\nwant it to hold %s", a.body, c.holds)
			}

			if by := a.header.Get("X-Gyrouter-Credential"); c.by != "" && by != c.by {
				t.Errorf("answered by %q, want %q", by, c.by)
			}
		})
	}
}
