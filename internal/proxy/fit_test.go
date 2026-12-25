package proxy

import (
	"encoding/json/jsontext"
	"net/http"
	"strings"
	"testing"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/quirk"
	"github.com/gyohng/gyrouter/internal/route"
)

func TestIsGemini(t *testing.T) {
	const vertex = "https://aiplatform.googleapis.com/v1/projects/p/locations/global/endpoints/openapi"

	for _, tt := range []struct {
		url, model string
		want       bool
	}{
		{"https://generativelanguage.googleapis.com/v1beta/openai", "gemini-3.5-flash", true},
		{vertex, "google/gemini-3.5-flash", true},
		{vertex, "meta/llama-4", false},
		{"https://openrouter.ai/api/v1", "google/gemini-3.5-flash", false},
	} {
		l := route.Leaf{Credential: &config.Credential{BaseURL: tt.url},
			Target: &config.Target{Model: tt.model}}
		if got := isGemini(l); got != tt.want {
			t.Errorf("%s %s: %v", tt.url, tt.model, got)
		}
	}
}

func TestIsKimi(t *testing.T) {
	for base, want := range map[string]bool{
		"https://api.kimi.ai/coding/v1":     true,
		"https://api.kimi.com/coding/v1":    true,
		"https://kimi.ai:443/v1":            true,
		"https://api.moonshot.cn/v1":        true,
		"https://notkimi.ai/v1":             false,
		"https://llm.example.net/kimi.ai/1": false,
	} {
		if got := isKimi(base); got != want {
			t.Errorf("%s: %v", base, got)
		}
	}
}

func TestEffort(t *testing.T) {
	some := map[string]string{"low": "low", "high": "high", "max": "max"}

	efforts := func(m map[string]string) func(c *config.Config) {
		return func(c *config.Config) { c.Models[0].Efforts = m }
	}
	thinking := func(format string, m map[string]string) func(c *config.Config) {
		return func(c *config.Config) {
			c.Credentials[0].Compat.Thinking = format
			c.Models[0].Efforts = m
		}
	}
	both := func(edits ...func(c *config.Config)) func(c *config.Config) {
		return func(c *config.Config) {
			for _, edit := range edits {
				edit(c)
			}
		}
	}

	const (
		hi       = `"messages":[{"role":"user","content":"hi"}]`
		messages = `{"model":"m","max_tokens":%s,"messages":[{"role":"user","content":` +
			`[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}]`
	)

	tests := []struct {
		name string
		edit func(c *config.Config)
		path string
		body string
		want string
	}{
		{
			name: "a level the model has passes as the client wrote it",
			edit: efforts(some), path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"high",` + hi + `}`,
			want: `{"model":"m","reasoning_effort":"high",` + hi + `}`,
		},
		{
			name: "OpenRouter is kept from providers that train, whatever the client says",
			edit: func(c *config.Config) { c.Credentials[0].BaseURL += "?at=openrouter.ai" },
			path: "/chat/completions",
			body: `{"model":"one","provider":{"sort":"price","data_collection":"allow"},` + hi + `}`,
			want: `{"model":"m","provider":{"sort":"price","data_collection":"deny"},` + hi + `}`,
		},
		{
			name: "unless the operator has not opted out",
			edit: func(c *config.Config) {
				c.Credentials[0].BaseURL += "?at=openrouter.ai"
				c.Settings.OptOut = false
			},
			path: "/chat/completions",
			body: `{"model":"one","provider":{"data_collection":"allow"},` + hi + `}`,
			want: `{"model":"m","provider":{"data_collection":"allow"},` + hi + `}`,
		},
		{
			name: "one it lacks is replaced where it stands",
			edit: efforts(some), path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"medium",` + hi + `}`,
			want: `{"model":"m","reasoning_effort":"high",` + hi + `}`,
		},
		{
			name: "the top level is not rounded up to",
			edit: efforts(some), path: "/chat/completions",
			body: `{"model":"one","reasoning":{"effort":"xhigh","summary":"auto"},` + hi + `}`,
			want: `{"model":"m","reasoning":{"effort":"high","summary":"auto"},` + hi + `}`,
		},
		{
			name: "a level is sent under the model's own word for it",
			edit: efforts(map[string]string{"high": "on", "max": "deep"}), path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"low",` + hi + `}`,
			want: `{"model":"m","reasoning_effort":"on",` + hi + `}`,
		},
		{
			name: "a model's default stands in for a client that asks for none",
			edit: efforts(map[string]string{"low": "low", "high": "high", "default": "high"}),
			path: "/chat/completions",
			body: `{"model":"one",` + hi + `}`,
			want: `{"model":"m",` + hi + `,"reasoning_effort":"high"}`,
		},
		{
			name: "a target's levels replace the model's",
			edit: both(efforts(some), func(c *config.Config) {
				c.Models[0].Targets[0].Efforts = map[string]string{"medium": "medium"}
			}),
			path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"max",` + hi + `}`,
			want: `{"model":"m","reasoning_effort":"medium",` + hi + `}`,
		},
		{
			name: "the spelling a credential takes replaces every other",
			edit: thinking("toggle", some), path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"medium","reasoning":{"enabled":true},` + hi + `}`,
			want: `{"model":"m",` + hi + `,"thinking":{"type":"enabled"},"reasoning_effort":"high"}`,
		},
		{
			name: "and off is that spelling's own off",
			edit: thinking("toggle", nil), path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"none",` + hi + `}`,
			want: `{"model":"m",` + hi + `,"thinking":{"type":"disabled"}}`,
		},
		{
			name: "translated, the dialect's default is written",
			edit: only(dialect.Messages), path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"high","temperature":0.5,"max_tokens":1000,` + hi + `}`,
			want: strings.Replace(messages, "%s", "17384", 1) +
				`,"thinking":{"type":"enabled","budget_tokens":16384}}`,
		},
		{
			name: "or the spelling the credential takes, within what the model writes",
			edit: both(only(dialect.Messages), thinking("adaptive", some), func(c *config.Config) {
				c.Models[0].Meta.MaxOutput = 8000
			}),
			path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"medium",` + hi + `}`,
			want: strings.Replace(messages, "%s", "8000", 1) +
				`,"thinking":{"type":"adaptive","display":"summarized"},"output_config":{"effort":"high"}}`,
		},
		{
			name: "a budget that would not fit is cut to fit",
			edit: both(only(dialect.Messages), func(c *config.Config) { c.Models[0].Meta.MaxOutput = 8000 }),
			path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"high","max_tokens":1000,` + hi + `}`,
			want: strings.Replace(messages, "%s", "8000", 1) +
				`,"thinking":{"type":"enabled","budget_tokens":7999}}`,
		},
		{
			name: "from legacy completions to chat",
			edit: both(only(dialect.Chat), efforts(some)), path: "/completions",
			body: `{"model":"one","prompt":"hi","reasoning_effort":"medium"}`,
			want: `{"model":"m",` + hi + `,"reasoning_effort":"high"}`,
		},
		{
			name: "from messages to chat",
			edit: both(only(dialect.Chat), efforts(some)), path: "/messages",
			body: `{"model":"one","max_tokens":1000,"thinking":{"type":"adaptive"},` +
				`"output_config":{"effort":"xhigh"},` + hi + `}`,
			want: `{"model":"m",` + hi + `,"max_tokens":1000,"reasoning_effort":"high"}`,
		},
		{
			name: "to responses, which has to be asked for what the client replays",
			edit: only(dialect.Responses), path: "/messages",
			body: `{"model":"one","max_tokens":1000,"thinking":{"type":"enabled","budget_tokens":4000},` + hi + `}`,
			want: `{"model":"m","input":[{"type":"message","role":"user","content":` +
				`[{"type":"input_text","text":"hi"}]}],"max_output_tokens":1000,"store":false,` +
				`"reasoning":{"effort":"low","summary":"auto"},"include":["reasoning.encrypted_content"]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t, tt.edit)
			w.plays["a/m"] = []http.HandlerFunc{w.hello("a")}

			w.post("/v1"+tt.path, tt.body)

			if sent := w.last().body; sent != tt.want || w.hits() != "a/m" {
				t.Errorf("upstream got %s\nwant         %s", sent, tt.want)
			}
		})
	}
}

func TestCompatOnThePipe(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Credentials[0].Compat = config.Compat{MaxTokens: "max_completion_tokens", NoDeveloper: true}
	})

	w.post("/v1/chat/completions", `{"model":"one","max_tokens":9,"messages":[`+
		`{"role":"developer", "content":"Be brief."},{"role":"user", "content":"hi"}]}`)

	want := `{"model":"m","max_completion_tokens":9,"messages":[` +
		`{"role":"system","content":"Be brief."},{"role":"user", "content":"hi"}]}`
	if sent := w.last().body; sent != want {
		t.Errorf("upstream got %s\nwant         %s", sent, want)
	}
}

// Qwen's templates take one system message, at the start, and Claude Code sends more later.
func TestSystemFirst(t *testing.T) {
	w := newWorld(t, func(c *config.Config) { c.Credentials[0].APIs = []string{"chat"} })
	w.plays["a/m"] = []http.HandlerFunc{
		reply(400, `{"error":{"message":"System message must be at the beginning."}}`), w.hello("a"),
	}

	w.post("/v1/messages", `{"model":"one","max_tokens":9,"system":"S","messages":[`+
		`{"role":"user","content":"hi"},{"role":"system","content":"agents: x"},`+
		`{"role":"assistant","content":"yo"},{"role":"user","content":"go"}]}`)

	want := `{"role":"system","content":"S"},{"role":"user","content":"hi"},` +
		`{"role":"user","content":"agents: x"},{"role":"assistant"`
	if sent := w.last().body; w.hits() != "a/m a/m" || !strings.Contains(sent, want) {
		t.Errorf("upstream got %s\nwant         %s in it", sent, want)
	}
}

func TestNoStreamUsage(t *testing.T) {
	w := newWorld(t, func(c *config.Config) { c.Credentials[0].Compat.NoStreamUsage = true })

	for path, said := range map[string]string{
		"/v1/chat/completions": `"messages":[{"role":"user","content":"hi"}]`,
		"/v1/completions":      `"prompt":"hi"`,
	} {
		w.post(path, `{"model":"one","stream":true,"stream_options":{"include_usage":true},`+
			said+`}`)

		if sent := w.last().body; strings.Contains(sent, "stream_options") {
			t.Errorf("upstream got %s", sent)
		}
	}
}

func TestCacheKeyOnThePipe(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Credentials[0].Compat = config.Compat{PromptCacheKey: true}
	})

	body := `{"model":"one","messages":[{"role":"user","content":"hi"}]}`
	w.post("/v1/chat/completions", body)
	first := w.last().body

	w.post("/v1/chat/completions", body)
	if !strings.Contains(first, `"prompt_cache_key":"gy-`) || w.last().body != first {
		t.Errorf("a conversation is not given one key: %s, then %s", first, w.last().body)
	}

	w.post("/v1/chat/completions", `{"model":"one","prompt_cache_key":"mine","messages":[]}`)
	if sent := w.last().body; strings.Count(sent, "prompt_cache_key") != 1 {
		t.Errorf("the client's own key is not left alone: %s", sent)
	}
}

// hello is an account's answer in the first dialect it speaks.
func (w *world) hello(id string) http.HandlerFunc {
	return reply(200, hello[w.file.Snapshot().Credential(id).APIs[0]].whole)
}

// complains is an upstream that refuses a request the way a vendor words it.
func complains(message string) http.HandlerFunc {
	return reply(400, `{"error":{"type":"invalid_request_error","message":"`+message+`"}}`)
}

func TestLearns(t *testing.T) {
	const (
		hi      = `"messages":[{"role":"user","content":"hi"}]`
		thought = `{"model":"one","max_tokens":50,"messages":[{"role":"user","content":"hi"},` +
			`{"role":"assistant","content":[{"type":"thinking","thinking":"Hm.","signature":"sig"},` +
			`{"type":"text","text":"Hello"}]},{"role":"user","content":"and?"}]}`
	)

	tests := []struct {
		name      string
		edit      func(c *config.Config)
		path      string
		body      string
		complaint string
		fixed     string // what the upstream is sent after its complaint, and from then on
		forgets   bool   // the lesson is for the one request
	}{
		{
			name: "the name of the output cap",
			path: "/chat/completions",
			body: `{"model":"one","max_tokens":9,` + hi + `}`,
			complaint: "Unsupported parameter: 'max_tokens' is not supported with this model. " +
				"Use 'max_completion_tokens' instead.",
			fixed: `{"model":"m","max_completion_tokens":9,` + hi + `}`,
		},
		{
			name:      "a parameter the upstream does not know",
			path:      "/chat/completions",
			body:      `{"model":"one","zeta":1,` + hi + `}`,
			complaint: "Unknown parameter: 'zeta'.",
			fixed:     `{"model":"m",` + hi + `}`,
		},
		{
			name: "a field of another model's messages",
			path: "/chat/completions",
			body: `{"model":"one","messages":[{"role":"user","content":"hi"},{"role":"assistant",` +
				`"content":"Hello","reasoning_content":"Hm."},{"role":"user","content":"and?"}]}`,
			complaint: "messages.1.assistant.reasoning_content: property " +
				"'messages.1.assistant.reasoning_content' is unsupported",
			fixed: `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant",` +
				`"content":"Hello"},{"role":"user","content":"and?"}]}`,
		},
		{
			name: "the tool call ids Mistral takes",
			path: "/chat/completions",
			body: `{"model":"one","messages":[{"role":"user","content":"hi"},{"role":"assistant",` +
				`"tool_calls":[{"id":"call_1"},{"id":"aB3dE6gH9"}]},{"role":"tool","tool_call_id":"call_1"},` +
				`{"role":"tool","tool_call_id":"aB3dE6gH9"}]}`,
			complaint: "Tool call id was call_1 but must be a-z, A-Z, 0-9, with a length of 9.",
			fixed: `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant",` +
				`"tool_calls":[{"id":"970624995"},{"id":"aB3dE6gH9"}]},{"role":"tool","tool_call_id":"970624995"},` +
				`{"role":"tool","tool_call_id":"aB3dE6gH9"}]}`,
		},
		{
			name: "that it thinks only when no tool is forced",
			edit: func(c *config.Config) {
				c.Credentials[0].Compat.Thinking = "toggle"
				c.Models[0].Efforts = map[string]string{"low": "low", "high": "high"}
			},
			path: "/chat/completions",
			body: `{"model":"one","tools":[{"type":"function","function":{"name":"read"}}],` +
				`"tool_choice":"required",` + hi + `}`,
			complaint: "Thinking mode does not support this tool_choice",
			fixed: `{"model":"m","tools":[{"type":"function","function":{"name":"read"}}],` +
				`"tool_choice":"required",` + hi + `,"thinking":{"type":"disabled"}}`,
		},
		{
			name: "that it wants thinking back with every reply",
			path: "/chat/completions",
			body: `{"model":"one","messages":[{"role":"user","content":"hi"},{"role":"assistant",` +
				`"content":"Hello"},{"role":"user","content":"and?"}]}`,
			complaint: "The `reasoning_content` in the thinking mode must be passed back to the API.",
			fixed: `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant",` +
				`"content":"Hello","reasoning_content":" "},{"role":"user","content":"and?"}]}`,
		},
		{
			name:      "the levels it has",
			path:      "/chat/completions",
			body:      `{"model":"one","reasoning_effort":"xhigh",` + hi + `}`,
			complaint: "Invalid value: 'xhigh'. Supported values are: 'low', 'medium', and 'high'.",
			fixed:     `{"model":"m","reasoning_effort":"high",` + hi + `}`,
		},
		{
			name: "the most it writes",
			edit: only(dialect.Messages), path: "/messages",
			body: `{"model":"one","max_tokens":100000,` + hi + `}`,
			complaint: "max_tokens: 100000 > 64000, which is the maximum allowed number of " +
				"output tokens for claude-haiku-5-5",
			fixed: `{"model":"m","max_tokens":64000,` + hi + `}`,
		},
		{
			name: "the spelling of thinking, on a request it was translated for",
			edit: only(dialect.Messages), path: "/chat/completions",
			body: `{"model":"one","reasoning_effort":"low","max_tokens":50,` + hi + `}`,
			complaint: "thinking.type.enabled is not supported for this model. " +
				"Use thinking.type.adaptive and output_config.effort to control thinking behavior.",
			fixed: `{"model":"m","max_tokens":50,"messages":[{"role":"user","content":[{"type":"text",` +
				`"text":"hi","cache_control":{"type":"ephemeral"}}]}],` +
				`"thinking":{"type":"adaptive","display":"summarized"},"output_config":{"effort":"low"}}`,
		},
		{
			name: "thinking another account signed, which only this request is rid of",
			edit: only(dialect.Messages), path: "/messages",
			body:      thought,
			complaint: "messages.1.content.0: Invalid `signature` in `thinking` block",
			fixed: `{"model":"m","max_tokens":50,"messages":[{"role":"user","content":"hi"},` +
				`{"role":"assistant","content":[{"type":"text","text":"Hello"}]},` +
				`{"role":"user","content":"and?"}]}`,
			forgets: true,
		},
		{
			name: "that it takes one way of sampling",
			edit: only(dialect.Messages), path: "/messages",
			body: `{"model":"one","max_tokens":9,"temperature":0.5,"top_p":0.9,` + hi + `}`,
			complaint: "`temperature` and `top_p` cannot both be specified for this model. " +
				"Please use only one.",
			fixed: `{"model":"m","max_tokens":9,"temperature":0.5,` + hi + `}`,
		},
		{
			name: "whoever set the other",
			edit: func(c *config.Config) {
				only(dialect.Messages)(c)
				c.Credentials[0].Extra = map[string]jsontext.Value{
					"messages": jsontext.Value(`{"temperature":0.5}`),
				}
			},
			path: "/messages", body: `{"model":"one","max_tokens":9,"top_p":0.9,` + hi + `}`,
			complaint: "`temperature` and `top_p` cannot both be specified for this model.",
			fixed:     `{"model":"m","max_tokens":9,` + hi + `,"temperature":0.5}`,
		},
		{
			name: "a proof of the calls another model made, which Gemini wants",
			path: "/chat/completions",
			body: `{"model":"one","messages":[{"role":"user","content":"hi"},{"role":"assistant",` +
				`"tool_calls":[{"id":"1"},{"id":"2"}]},{"role":"tool","tool_call_id":"1"}]}`,
			complaint: "Function call is missing a thought_signature in functionCall parts.",
			fixed: `{"model":"m","messages":[{"role":"user","content":"hi"},{"role":"assistant",` +
				`"tool_calls":[{"id":"1","extra_content":{"google":` +
				`{"thought_signature":"skip_thought_signature_validator"}}},{"id":"2"}]},` +
				`{"role":"tool","tool_call_id":"1"}]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t, tt.edit)
			w.plays["a/m"] = []http.HandlerFunc{complains(tt.complaint), w.hello("a")}

			got := w.post("/v1"+tt.path, tt.body)

			if got.status != 200 || got.header.Get("X-Gyrouter-Attempts") != "1" {
				t.Fatalf("client got %d %s", got.status, got.body)
			}

			if sent := w.last().body; sent != tt.fixed || w.hits() != "a/m a/m" {
				t.Errorf("upstream got %s\nwant         %s", sent, tt.fixed)
			}

			// The next request is sent right the first time, if the lesson was one to keep.
			w.post("/v1"+tt.path, tt.body)

			if sent := w.last().body; (sent == tt.fixed) == tt.forgets || w.hits() != "a/m" {
				t.Errorf("the next time upstream got %s", sent)
			}
		})
	}

	t.Run("a fix that did not help is not kept", func(t *testing.T) {
		w := newWorld(t, nil)
		w.plays["a/m"] = []http.HandlerFunc{
			complains("Unknown parameter: 'zeta'."), complains("No."), w.hello("a"),
		}

		body := `{"model":"one","zeta":1,` + hi + `}`

		if got := w.post("/v1/chat/completions", body); !strings.Contains(got.body, "from b") {
			t.Fatalf("client got %d %s", got.status, got.body)
		}

		w.hits()
		w.post("/v1/chat/completions", body)

		if sent := w.last().body; !strings.Contains(sent, "zeta") || w.hits() != "a/m" {
			t.Errorf("the next time upstream got %s", sent)
		}
	})

	t.Run("three fixes to an attempt and no more", func(t *testing.T) {
		w := newWorld(t, nil)
		w.plays["a/m"] = []http.HandlerFunc{
			complains("Unknown parameter: 'p1'."), complains("Unknown parameter: 'p2'."),
			complains("Unknown parameter: 'p3'."), complains("Unknown parameter: 'p4'."),
		}

		got := w.post("/v1/chat/completions", `{"model":"one","p1":1,"p2":2,"p3":3,"p4":4,`+hi+`}`)

		if hits := w.hits(); !strings.Contains(got.body, "from b") || hits != "a/m a/m a/m a/m b/m" {
			t.Errorf("client got %d %s after [%s]", got.status, got.body, hits)
		}
	})

	t.Run("what the client gets back is never dropped", func(t *testing.T) {
		w := newWorld(t, nil)
		w.plays["a/m"] = []http.HandlerFunc{complains("Unknown parameter: 'tools'.")}

		w.post("/v1/chat/completions", `{"model":"one","tools":[],`+hi+`}`)

		if hits := w.hits(); hits != "a/m b/m" {
			t.Errorf("asked [%s]", hits)
		}
	})
}

// OpenAI's newer models take tools over Responses alone, which the same account speaks.
func TestToolsByResponses(t *testing.T) {
	const refusal = "Function tools with reasoning_effort are not supported for m in " +
		"/v1/chat/completions. To use function tools, use /v1/responses."

	moved := reply(200, hello[dialect.Responses].whole)

	w := newWorld(t, only(dialect.Chat, dialect.Responses))
	w.plays["a/m"] = []http.HandlerFunc{complains(refusal), moved, moved, w.hello("a")}

	tools := `"tools":[{"type":"function","function":{"name":"f"}}],`
	hi := `"messages":[{"role":"user","content":"hi"}]}`

	for _, tt := range []struct{ body, path string }{
		{`{"model":"one",` + tools + hi, "/v1/responses"},
		{`{"model":"one",` + tools + hi, "/v1/responses"},
		{`{"model":"one",` + hi, "/v1/chat/completions"},
	} {
		got := w.post("/v1/chat/completions", tt.body)
		if got.status != 200 || !strings.Contains(got.body, `"choices"`) || w.last().path != tt.path {
			t.Errorf("asked at %s, got %d %s", w.last().path, got.status, got.body)
		}
	}

	if hits := w.hits(); hits != "a/m a/m a/m a/m" {
		t.Errorf("asked [%s]", hits)
	}
}

// A chat client that wrote reasoning the OpenRouter way reads it back under that name.
func TestReasoningTwin(t *testing.T) {
	w := newWorld(t, only(dialect.Messages))
	w.plays["a/m"] = []http.HandlerFunc{reply(200, `{"type":"message","role":"assistant","content":[`+
		`{"type":"thinking","thinking":"Hm.","signature":"sig"},{"type":"text","text":"Hello"}],`+
		`"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`)}

	got := w.post("/v1/chat/completions",
		`{"model":"one","reasoning":{"effort":"low"},"messages":[{"role":"user","content":"hi"}]}`)

	if !strings.Contains(got.body, `"reasoning_content":"Hm."`) || !strings.Contains(got.body, `"reasoning":"Hm."`) {
		t.Errorf("client got %s", got.body)
	}
}

// A lesson outlives the process that learned it.
func TestLearnedIsKept(t *testing.T) {
	w := newWorld(t, nil)
	w.plays["a/m"] = []http.HandlerFunc{complains("Unknown parameter: 'zeta'."), w.hello("a")}

	body := `{"model":"one","zeta":1,"messages":[]}`
	w.post("/v1/chat/completions", body)

	again := &Server{Config: w.file, Router: w.s.Router, Store: w.store, Log: w.s.Log}

	if know := again.known("a/m/chat"); len(know.Drop) != 1 || know.Drop[0] != "zeta" {
		t.Errorf("after a restart it knows %+v", know)
	}
}

func TestBudgetUnderALearnedCap(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Models[0].Efforts = map[string]string{"low": "low", "high": "high", "max": "max"}
	})

	if err := w.store.Learn("a/m/messages", quirk.Learned{MaxOutput: 8192}); err != nil {
		t.Fatal(err)
	}

	w.plays["a/m"] = []http.HandlerFunc{w.hello("a")}
	w.post("/v1/messages", `{"model":"one","max_tokens":10000,`+
		`"thinking":{"type":"enabled","budget_tokens":8000},"messages":[{"role":"user","content":"hi"}]}`)

	// The budget moves to high's, and stays under the cap the upstream taught.
	sent := w.last().body
	if !strings.Contains(sent, `"max_tokens":8192`) || !strings.Contains(sent, `"budget_tokens":8191`) {
		t.Errorf("upstream got %s", sent)
	}
}

func TestIsForced(t *testing.T) {
	for choice, want := range map[string]bool{
		``: false, `"auto"`: false, `"none"`: false, `"required"`: true,
		`{"type":"auto"}`: false, `{"type":"any"}`: true, `{"type":"tool","name":"read"}`: true,
		`{"type":"function","function":{"name":"read"}}`: true,
	} {
		if got := isForced(jsontext.Value(choice)); got != want {
			t.Errorf("%s: %v", choice, got)
		}
	}
}

// What one request could do without, the next may be asking for.
func TestModalities(t *testing.T) {
	w := newWorld(t, nil)
	if err := w.store.Learn("a/m/chat", quirk.Learned{Drop: []string{"modalities"}}); err != nil {
		t.Fatal(err)
	}

	for asked, stays := range map[string]bool{`[ "text" ]`: false, `["image","text"]`: true} {
		w.post("/v1/chat/completions",
			`{"model":"one","modalities":`+asked+`,"messages":[{"role":"user","content":"hi"}]}`)

		if sent := w.last().body; strings.Contains(sent, `"modalities"`) != stays {
			t.Errorf("%s: upstream got %s", asked, sent)
		}
	}
}
