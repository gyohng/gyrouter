package proxy

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

// hello is one answer — "Hello", five tokens in and two out — as an upstream of each
// dialect gives it, streamed and whole.
var hello = map[string]struct {
	stream []string
	whole  string
}{
	dialect.Chat: {
		stream: chatStream,
		whole: `{"choices":[{"message":{"role":"assistant","content":"Hello"},"finish_reason":"stop"}],` +
			`"usage":{"prompt_tokens":5,"completion_tokens":2}}`,
	},
	dialect.Messages: {
		stream: []string{
			sse("message_start", `{"type":"message_start","message":{"usage":{"input_tokens":5}}}`),
			sse("content_block_start",
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
			sse("content_block_delta",
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hel"}}`),
			sse("content_block_delta",
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"lo"}}`),
			sse("content_block_stop", `{"type":"content_block_stop","index":0}`),
			sse("message_delta",
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`),
			sse("message_stop", `{"type":"message_stop"}`),
		},
		whole: `{"type":"message","role":"assistant","content":[{"type":"text","text":"Hello"}],` +
			`"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`,
	},
	dialect.Responses: {
		stream: []string{
			sse("response.created", `{"type":"response.created","response":{"id":"resp_1"}}`),
			sse("response.output_item.added",
				`{"type":"response.output_item.added","output_index":0,"item":{"type":"message"}}`),
			sse("response.output_text.delta", `{"type":"response.output_text.delta","delta":"Hel"}`),
			sse("response.output_text.delta", `{"type":"response.output_text.delta","delta":"lo"}`),
			sse("response.completed", `{"type":"response.completed","response":`+
				`{"status":"completed","usage":{"input_tokens":5,"output_tokens":2}}}`),
		},
		whole: `{"status":"completed","output":[{"type":"message","role":"assistant",` +
			`"content":[{"type":"output_text","text":"Hello"}]}],"usage":{"input_tokens":5,"output_tokens":2}}`,
	},
}

var asks = map[string]string{
	dialect.Chat: ask, dialect.Messages: ask, dialect.Responses: `{"model":"one","input":"hi"}`,
}

// streamed is a request body asking for a stream, and for the usage a chat stream leaves
// out unless asked.
func streamed(body string) string {
	return strings.Replace(body, "{", `{"stream":true,"stream_options":{"include_usage":true},`, 1)
}

// only makes both accounts speak nothing but the dialects given.
func only(apis ...string) func(c *config.Config) {
	return func(c *config.Config) {
		for i := range c.Credentials {
			c.Credentials[i].APIs = apis
		}
	}
}

// heard is an answer as a client of the dialect reads it: its text, why it stopped, and
// the tokens counted.
func heard(t *testing.T, client string, a answer) string {
	t.Helper()

	codec := dialect.For(client)

	var events []dialect.Event

	if strings.HasPrefix(a.header.Get("Content-Type"), "text/event-stream") {
		scan := dialect.NewScanner(strings.NewReader(a.body))
		rd := codec.Reader()

		for {
			f, err := scan.Next()
			if err != nil {
				break
			}

			events = append(events, rd.Read(f)...)
		}
	} else {
		var err error
		if events, err = codec.Decode([]byte(a.body)); err != nil {
			t.Fatalf("%v: %s", err, a.body)
		}
	}

	var (
		text  strings.Builder
		stop  string
		usage dialect.Usage
	)

	for _, e := range events {
		switch e.Kind {
		case "text":
			text.WriteString(e.Text)
		case "stop":
			stop = e.Stop
		case "usage":
			usage.Add(*e.Usage)
		case "error":
			stop = "error: " + e.Err.Message
		}
	}

	return fmt.Sprintf("%s, %s, %d in, %d out", text.String(), stop, usage.Input, usage.Output)
}

func TestTranslates(t *testing.T) {
	dialects := []string{dialect.Chat, dialect.Responses, dialect.Messages}

	for _, client := range dialects {
		for _, upstream := range dialects {
			// The upstream may stream or not whatever it was asked, and the client gets
			// what it asked for either way.
			for _, form := range []struct {
				name            string
				asked, answered bool // for a stream, by the client; with one, by the upstream
			}{
				{"whole", false, false}, {"streamed", true, true},
				{"streamed from a whole answer", true, false}, {"whole from a stream", false, true},
			} {
				t.Run(client+" from "+upstream+", "+form.name, func(t *testing.T) {
					w := newWorld(t, only(upstream))

					w.plays["a/m"] = []http.HandlerFunc{reply(200, hello[upstream].whole)}
					if form.answered {
						w.plays["a/m"] = []http.HandlerFunc{events(hello[upstream].stream...)}
					}

					body, media := asks[client], "application/json"
					if form.asked {
						body, media = streamed(body), "text/event-stream"
					}

					got := w.post("/v1"+paths[client], body, "anthropic-beta", "tools-2026")

					if got.status != 200 || got.header.Get("Content-Type") != media {
						t.Fatalf("client got %d %s: %s", got.status, got.header.Get("Content-Type"), got.body)
					}

					if h := heard(t, client, got); h != "Hello, end, 5 in, 2 out" {
						t.Errorf("client heard %q in %s", h, got.body)
					}

					sent := w.last()
					isPassed := sent.header.Get("Anthropic-Beta") != ""
					isPipe := client == dialect.Messages && upstream == client
					if sent.path != "/v1"+paths[upstream] || isPassed != isPipe {
						t.Errorf("upstream was asked at %s with %v", sent.path, sent.header)
					}

					if !strings.Contains(sent.body, `"model":"m"`) || !strings.Contains(sent.body, `hi`) {
						t.Errorf("upstream got %s", sent.body)
					}
				})
			}
		}
	}
}

func TestTranslatedFailures(t *testing.T) {
	const overloaded = `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`

	stream := hello[dialect.Messages].stream
	audio := `{"model":"one","messages":[{"role":"user","content":[` +
		`{"type":"input_audio","input_audio":{"data":"UklGRg==","format":"wav"}}]}]}`

	tests := []struct {
		name   string
		a      http.HandlerFunc // account a speaks messages; b speaks chat and answers "from b"
		body   string           // ask when empty
		status int
		heard  string
		hits   string
	}{
		{
			name:   "an error before anything was said goes to the next target",
			a:      events(stream[0], sse("error", overloaded)),
			body:   streamed(ask),
			status: 200, heard: "Hello, end, 5 in, 2 out", hits: "a/m b/m",
		},
		{
			name:   "an error after that is the client's to hear",
			a:      events(stream[0], stream[1], stream[2], sse("error", overloaded)),
			body:   streamed(ask),
			status: 200, heard: "Hel, error: Overloaded, 0 in, 0 out", hits: "a/m",
		},
		{
			name:   "a stream that stops short is an error",
			a:      events(stream[:3]...),
			body:   streamed(ask),
			status: 200, heard: "Hel, error: the upstream's answer stopped short, 0 in, 0 out", hits: "a/m",
		},
		{
			name:   "one that stops short of a whole answer was never begun",
			a:      events(stream[:3]...),
			status: 200, heard: "from b, end, 5 in, 2 out", hits: "a/m b/m",
		},
		{
			name:   "an error with a status of 200",
			a:      reply(200, overloaded),
			status: 200, heard: "from b, end, 5 in, 2 out", hits: "a/m b/m",
		},
		{
			name:   "an answer that is none",
			a:      reply(200, `{"hello":"there"}`),
			status: 200, heard: "from b, end, 5 in, 2 out", hits: "a/m b/m",
		},
		{
			name: "what a dialect cannot carry is left to a target that can",
			body: audio, status: 200, heard: "from b, end, 5 in, 2 out", hits: "b/m",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t, func(c *config.Config) {
				c.Credentials[0].APIs = []string{dialect.Messages}
				c.Credentials[1].APIs = []string{dialect.Chat}
			})

			if tt.a != nil {
				w.plays["a/m"] = []http.HandlerFunc{tt.a}
			}

			got := w.post("/v1/chat/completions", cmp.Or(tt.body, ask))

			if got.status != tt.status {
				t.Fatalf("client got %d %s", got.status, got.body)
			}

			if h := heard(t, dialect.Chat, got); h != tt.heard {
				t.Errorf("client heard %q, want %q\n%s", h, tt.heard, got.body)
			}

			if hits := w.hits(); hits != tt.hits {
				t.Errorf("asked [%s], want [%s]", hits, tt.hits)
			}
		})
	}

	t.Run("and refused when no target can", func(t *testing.T) {
		w := newWorld(t, only(dialect.Messages))

		got := w.post("/v1/chat/completions", audio)
		if got.status != 400 || !strings.Contains(got.body, "messages cannot carry audio") || w.hits() != "" {
			t.Errorf("client got %d %s", got.status, got.body)
		}
	})
}

func TestTranslatedRequest(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		only(dialect.Chat)(c)

		c.Credentials[0].Compat = config.Compat{PromptCacheKey: true, MaxTokens: "max_completion_tokens"}
		c.Credentials[0].Extra = map[string]jsontext.Value{
			"chat":     jsontext.Value(`{"service_tier":"flex","seed":1}`),
			"messages": jsontext.Value(`{"never":"here"}`),
		}
		c.Models[0].Targets[0].Extra = map[string]jsontext.Value{"chat": jsontext.Value(`{"seed":null}`)}
		c.Models[0].Meta.MaxOutput = 4096
	})

	turn := func(more string) string {
		w.post("/v1/messages", `{"model":"one","max_tokens":100,"metadata":{"user_id":"u1"},`+
			`"system":"Be brief.","messages":[{"role":"user","content":"hi"}`+more+`]}`)

		return w.last().body
	}

	first := turn("")
	later := turn(`,{"role":"assistant","content":"Hello"},{"role":"user","content":"and?"}`)

	want := `{"model":"m","messages":[{"role":"system","content":"Be brief."},` +
		`{"role":"user","content":"hi"}],"max_completion_tokens":100,` +
		`"prompt_cache_key":"gy-08c47b07b56747f3","service_tier":"flex"}`
	if first != want {
		t.Errorf("upstream got %s\nwant         %s", first, want)
	}

	if !strings.Contains(later, `"prompt_cache_key":"gy-08c47b07b56747f3"`) {
		t.Errorf("a later turn of the conversation has another cache key: %s", later)
	}
}

func TestStopSequences(t *testing.T) {
	for stops, want := range map[string]string{
		``: "/v1/responses", `"stop_sequences":["END"],`: "/v1/chat/completions",
	} {
		w := newWorld(t, only(dialect.Responses, dialect.Chat))
		w.post("/v1/messages", `{"model":"one","max_tokens":100,`+stops+
			`"messages":[{"role":"user","content":"hi"}]}`)

		if got := w.last().path; got != want {
			t.Errorf("%s was asked at %s, want %s", stops, got, want)
		}
	}
}

func TestLinkedFile(t *testing.T) {
	w := newWorld(t, only(dialect.Chat, dialect.Responses))
	w.post("/v1/messages", `{"model":"one","max_tokens":100,"messages":[{"role":"user","content":[`+
		`{"type":"document","source":{"type":"url","url":"https://example.com/a.pdf"}}]}]}`)

	if got := w.last().path; got != "/v1/responses" {
		t.Errorf("a linked file was asked at %s, where it cannot be said", got)
	}
}

func TestNoPipe(t *testing.T) {
	w := newWorld(t, func(c *config.Config) { c.Credentials[0].Compat.NoPipe = true })

	got := w.post("/v1/chat/completions", `{ "zeta":1, "messages":[{"role":"user","content":"hi"}], "model":"one" }`)

	// The request is written anew, its unknown fields with it, and so is the answer.
	want := `{"model":"m","messages":[{"role":"user","content":"hi"}],"zeta":1}`
	if sent := w.last(); sent.body != want || sent.path != "/v1/chat/completions" {
		t.Errorf("upstream got %s at %s\nwant         %s", sent.body, sent.path, want)
	}

	if !strings.Contains(got.body, `"object":"chat.completion"`) || !strings.Contains(got.body, "from a") {
		t.Errorf("client got %s", got.body)
	}
}

// A conversation that began on another vendor goes to Anthropic without that one's thinking,
// and with none asked for while its tool call is open.
func TestThinkingFromElsewhere(t *testing.T) {
	w := newWorld(t, only(dialect.Messages))

	w.post("/v1/messages", `{"model":"one","max_tokens":2000,`+
		`"thinking":{"type":"enabled","budget_tokens":1024},"messages":[{"role":"user","content":"hi"},`+
		`{"role":"assistant","content":[{"type":"thinking","thinking":"Hm.","signature":"gy:chat:"},`+
		`{"type":"tool_use","id":"c","name":"f","input":{}}]},`+
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c","content":"ok"}]}]}`)

	const want = `{"model":"m","max_tokens":2000,"messages":[{"role":"user","content":"hi"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"c","name":"f","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c","content":"ok"}]}]}`

	if sent := w.last().body; sent != want {
		t.Errorf("upstream got %s\nwant         %s", sent, want)
	}
}

func TestEffortWrittenAnew(t *testing.T) {
	w := newWorld(t, func(c *config.Config) { c.Credentials[0].Compat.NoPipe = true })

	w.post("/v1/responses", `{"model":"one","reasoning":{"effort":"high"},"input":[`+
		`{"type":"configuration_update","reasoning":{"effort":"low"}},`+
		`{"role":"user","content":"hi"}]}`)

	if sent := w.last().body; !strings.Contains(sent, `"reasoning":{"effort":"low"}`) {
		t.Errorf("the last change of effort is lost: %s", sent)
	}

	w.post("/v1/messages", `{"model":"folder/solo","max_tokens":9,"output_config":{"effort":"low"},`+
		`"messages":[{"role":"system","content":[],"output_config":{"effort":"high"}},`+
		`{"role":"user","content":"hi"}]}`)

	if sent := w.last().body; !strings.Contains(sent, `"output_config":{"effort":"high"}`) {
		t.Errorf("the last change of Anthropic's effort is lost: %s", sent)
	}
}

func TestCountTokens(t *testing.T) {
	const body = `{"model":"one","system":"Be brief.","messages":[{"role":"user","content":"Twelve chars"}]}`

	t.Run("asked of an upstream that counts", func(t *testing.T) {
		w := newWorld(t, func(c *config.Config) {
			c.Credentials[0].Extra = map[string]jsontext.Value{"messages": jsontext.Value(`{"max_tokens":9}`)}
		})
		w.plays["a/m"] = []http.HandlerFunc{reply(200, `{"input_tokens":17}`)}

		got := w.post("/v1/messages/count_tokens", body)
		if got.body != `{"input_tokens":17}` {
			t.Errorf("client got %d %s", got.status, got.body)
		}

		// What is laid over a generation request has no place in a count.
		if sent := w.last(); sent.path != "/v1/messages/count_tokens" || strings.Contains(sent.body, "max_tokens") {
			t.Errorf("upstream got %s at %s", sent.body, sent.path)
		}
	})

	t.Run("estimated for one that cannot", func(t *testing.T) {
		w := newWorld(t, only(dialect.Chat))

		got := w.post("/v1/messages/count_tokens", body)
		if got.status != 200 || got.body != `{"input_tokens":5}` || w.hits() != "" {
			t.Errorf("client got %d %s", got.status, got.body)
		}
	})

	t.Run("a count is no news of a target", func(t *testing.T) {
		w := newWorld(t, nil)
		w.plays["a/m"] = []http.HandlerFunc{reply(404, `{"error":"no such path"}`)}
		w.plays["b/m"] = []http.HandlerFunc{reply(429, `{"error":{"message":"Rate limit reached"}}`)}

		for range 2 {
			got := w.post("/v1/messages/count_tokens", body)
			if got.status != 200 || got.body != `{"input_tokens":5}` {
				t.Errorf("client got %d %s", got.status, got.body)
			}
		}

		if hits := w.hits(); hits != "a/m b/m a/m b/m" {
			t.Errorf("a count cooled a model: tried %s", hits)
		}
	})
}

func TestCompletions(t *testing.T) {
	const body = `{"model":"one","prompt":"Once upon a time","max_tokens":20,"stop":"\n"}`

	t.Run("piped to an upstream that has them", func(t *testing.T) {
		w := newWorld(t, nil)
		w.plays["a/m"] = []http.HandlerFunc{reply(200, `{"choices":[{"text":" there was"}]}`)}

		got := w.post("/v1/completions", body)
		if got.body != `{"choices":[{"text":" there was"}]}` || w.last().path != "/v1/completions" {
			t.Errorf("client got %s from %s", got.body, w.last().path)
		}
	})

	t.Run("asked as chat of one that has not", func(t *testing.T) {
		w := newWorld(t, only(dialect.Chat))

		got := w.post("/v1/completions", body)

		want := `{"model":"m","messages":[{"role":"user","content":"Once upon a time"}],` +
			`"max_tokens":20,"stop":["\n"]}`
		if sent := w.last(); sent.body != want || sent.path != "/v1/chat/completions" {
			t.Errorf("upstream got %s at %s\nwant         %s", sent.body, sent.path, want)
		}

		for _, part := range []string{`"object":"text_completion"`, `"text":"from a"`, `"finish_reason":"stop"`,
			`"prompt_tokens":5`} {
			if !strings.Contains(got.body, part) {
				t.Errorf("client got %s, without %s", got.body, part)
			}
		}
	})

	t.Run("streamed", func(t *testing.T) {
		w := newWorld(t, only(dialect.Chat))

		got := w.post("/v1/completions", streamed(body))

		for _, part := range []string{`"text":"Hel"`, `"text":"lo"`, `"finish_reason":"stop"`,
			`"completion_tokens":2`, "data: [DONE]\n\n"} {
			if !strings.Contains(got.body, part) {
				t.Errorf("client got %s, without %s", got.body, part)
			}
		}
	})

	t.Run("refused when the prompt is not one text", func(t *testing.T) {
		w := newWorld(t, only(dialect.Chat))

		got := w.post("/v1/completions", `{"model":"one","prompt":["a","b"]}`)
		if got.status != 400 || !strings.Contains(got.body, "prompt has to be one piece of text") {
			t.Errorf("client got %d %s", got.status, got.body)
		}
	})
}
