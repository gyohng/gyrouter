package effort

import (
	"testing"

	"github.com/gyohng/gyrouter/internal/shallow"
)

func body(t *testing.T, s string) *shallow.Object {
	t.Helper()

	o, err := shallow.Parse([]byte(s))
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}

	return o
}

func TestRead(t *testing.T) {
	tests := []struct {
		body string
		want Intent
	}{
		{`{}`, Intent{}},
		{`{"output_config":{"effort":"high","format":{}},"thinking":{"type":"adaptive"}}`,
			Intent{Level: "high", Field: "output_config.effort", Wrote: "high"}},
		{`{"reasoning_effort":"Extra_High"}`,
			Intent{Level: "xhigh", Field: "reasoning_effort", Wrote: "Extra_High"}},
		{`{"reasoning":{"effort":"med","summary":"auto"}}`,
			Intent{Level: "medium", Field: "reasoning.effort", Wrote: "med"}},
		{`{"reasoning":{"effort":"medium"},"input":[{"role":"user","content":"hi"},` +
			`{"type":"configuration_update","reasoning":{"effort":"high"}},` +
			`{"type":"configuration_update","reasoning":{"effort":"low"}}]}`,
			Intent{Level: "low", Field: "input", Wrote: "low"}},
		{`{"output_config":{"effort":"low"},"messages":[{"role":"user","content":"hi"},` +
			`{"role":"system","content":[],"output_config":{"effort":"high"}}]}`,
			Intent{Level: "high", Field: "messages", Wrote: "high"}},
		{`{"extra_body":{"google":{"thinking_config":{"thinking_level":"low"}}}}`,
			Intent{Level: "low", Field: googleLevel, Wrote: "low"}},
		{`{"extra_body":{"google":{"thinking_config":{"thinking_budget":20000}}}}`,
			Intent{Level: "high", Budget: 20000, Field: googleBudget}},
		{`{"extra_body":{"google":{"thinking_config":{"thinking_budget":0}}}}`,
			Intent{Level: "none", Field: googleBudget}},
		{`{"extra_body":{"google":{"thinking_config":{"thinking_budget":-1}}}}`, Intent{}},
		{`{"reasoning":{"max_tokens":20000}}`,
			Intent{Level: "high", Budget: 20000, Field: "reasoning.max_tokens"}},
		{`{"reasoning":{"enabled":false,"effort":"high"}}`, Intent{Level: "none", Field: "reasoning.enabled"}},
		{`{"reasoning":{"enabled":true}}`, Intent{On: true, Field: "reasoning.enabled"}},
		{`{"thinking":{"type":"enabled","budget_tokens":1500}}`,
			Intent{Level: "minimal", Budget: 1500, Field: "thinking.budget_tokens"}},
		{`{"thinking":{"type":"adaptive"}}`, Intent{On: true, Field: "thinking.type"}},
		{`{"thinking":{"type":"enabled"}}`, Intent{On: true, Field: "thinking.type"}},
		{`{"thinking":{"type":"disabled"},"output_config":{"effort":"high"}}`,
			Intent{Level: "none", Field: "thinking.type"}},
		{`{"enable_thinking":true,"thinking_budget":4000}`,
			Intent{Level: "low", Budget: 4000, Field: "thinking_budget"}},
		{`{"enable_thinking":false}`, Intent{Level: "none", Field: "enable_thinking"}},
		{`{"chat_template_kwargs":{"enable_thinking":true}}`,
			Intent{On: true, Field: "chat_template_kwargs.enable_thinking"}},
		{`{"thinking":"high"}`, Intent{Level: "high", Field: "thinking", Wrote: "high"}},
		{`{"enable_thinking":true,"thinking_token_budget":4096}`,
			Intent{Level: "low", Budget: 4096, Field: "thinking_token_budget"}},
		{`{"thinking":{"type":"enabled"},"thinking_budget_tokens":9000}`,
			Intent{Level: "medium", Budget: 9000, Field: "thinking_budget_tokens"}},
		{`{"reasoning_effort":"high","thinking_token_budget":3072}`,
			Intent{Level: "high", Budget: 3072, Field: "reasoning_effort", Wrote: "high"}},
		{`{"reasoning_budget_tokens":9000,"thinking_budget_tokens":100}`,
			Intent{Level: "medium", Budget: 9000, Field: "reasoning_budget_tokens"}},
		{`{"chat_template_args":{"enable_thinking":false}}`,
			Intent{Level: "none", Field: "chat_template_args.enable_thinking"}},
		{`{"chat_template_kwargs":{"thinking":false}}`,
			Intent{Level: "none", Field: "chat_template_kwargs.thinking"}},
		{`{"chat_template_kwargs":{"enable_thinking":true,"reasoning_effort":"low"}}`,
			Intent{Level: "low", Field: "chat_template_kwargs.reasoning_effort", Wrote: "low"}},
		{`{"reasoning_effort":"plenty","thinking":"yes"}`, Intent{}},
	}

	for _, tt := range tests {
		if got := Read(body(t, tt.body)); got != tt.want {
			t.Errorf("%s\n got %+v\nwant %+v", tt.body, got, tt.want)
		}
	}
}

func TestNamed(t *testing.T) {
	tests := []struct{ model, name, level string }{
		{"glm/glm-5(high)", "glm/glm-5", "high"},
		{"glm/glm-5(Off)", "glm/glm-5", "none"},
		{"glm/glm-5", "glm/glm-5", ""},
		{"glm/glm-5(fast)", "glm/glm-5(fast)", ""},
		{"glm/glm-5(high", "glm/glm-5(high", ""},
	}

	for _, tt := range tests {
		if name, level := Named(tt.model); name != tt.name || level != tt.level {
			t.Errorf("Named(%q) = %q, %q; want %q, %q", tt.model, name, level, tt.name, tt.level)
		}
	}
}

func TestPick(t *testing.T) {
	some := map[string]string{"low": "low", "high": "high", "max": "max", "default": "high"}

	tests := []struct {
		name    string
		efforts map[string]string
		picks   map[string]string // level asked → literal sent
	}{
		{"no list: every level as it is", nil, map[string]string{"none": "none", "xhigh": "xhigh"}},
		{"a default alone lists nothing", map[string]string{"default": "low"}, map[string]string{"max": "max"}},
		{"up to the next level, but not onto the top", some, map[string]string{
			"none": "low", "minimal": "low", "low": "low", "medium": "high", "high": "high",
			"xhigh": "high", "max": "max",
		}},
		{"an entry may point elsewhere, and none may be listed",
			map[string]string{"none": "off", "high": "high", "xhigh": "max", "max": "max"},
			map[string]string{"none": "off", "low": "high", "xhigh": "max"}},
		{"a single entry pins the model", map[string]string{"max": "max"},
			map[string]string{"none": "max", "low": "max", "max": "max"}},
		{"down when nothing is above", map[string]string{"low": "l", "medium": "m"},
			map[string]string{"max": "m", "high": "m", "minimal": "l"}},
		{"two levels: the top only by name", map[string]string{"low": "low", "max": "max"},
			map[string]string{"medium": "low", "xhigh": "low", "max": "max", "minimal": "low"}},
	}

	for _, tt := range tests {
		for asked, want := range tt.picks {
			if _, got := Pick(tt.efforts, asked); got != want {
				t.Errorf("%s: %s is sent as %q, want %q", tt.name, asked, got, want)
			}
		}
	}
}

func TestApply(t *testing.T) {
	some := map[string]string{"low": "low", "high": "high", "max": "max"}

	tests := []struct {
		name    string
		body    string
		efforts map[string]string
		target  Target
		want    string
	}{
		{
			name: "nothing asked, nothing said",
			body: `{"model":"m"}`, efforts: some, target: Target{Dialect: "chat", Format: "toggle"},
			want: `{"model":"m"}`,
		},
		{
			name: "nothing asked, of an upstream that takes no word of it",
			body: `{"model":"m","reasoning":{"summary":"auto"}}`, efforts: some,
			target: Target{Dialect: "responses", Format: "off"},
			want:   `{"model":"m"}`,
		},
		{
			name: "Baseten's name for the template's switch, where vLLM's is wanted",
			body: `{"model":"m","chat_template_args":{"enable_thinking":true}}`, efforts: nil,
			target: Target{Dialect: "chat", Format: "template"},
			want:   `{"model":"m","chat_template_kwargs":{"enable_thinking":true}}`,
		},
		{
			name: "Google's own spelling, going to Google",
			body: `{"extra_body":{"google":{"thinking_config":{"thinking_level":"medium",` +
				`"include_thoughts":true}}}}`, efforts: some,
			target: Target{Dialect: "chat", Format: "effort", Google: true},
			want: `{"extra_body":{"google":{"thinking_config":{"thinking_level":"high",` +
				`"include_thoughts":true}}}}`,
		},
		{
			name:   "to a Gemini that takes no word of thinking",
			body:   `{"model":"m","extra_body":{"google":{"thinking_config":{"thinking_level":"high"}}}}`,
			target: Target{Dialect: "chat", Format: "off", Google: true},
			want:   `{"model":"m"}`,
		},
		{
			name:   "with no level, going elsewhere",
			body:   `{"model":"m","extra_body":{"google":{"thinking_config":{"thinking_budget":-1}}}}`,
			target: Target{Dialect: "chat"},
			want:   `{"model":"m"}`,
		},
		{
			name: "with no level, which leaves the default to Gemini",
			body: `{"extra_body":{"google":{"thinking_config":{"thinking_budget":-1,` +
				`"include_thoughts":true}}}}`, efforts: map[string]string{"low": "low", "default": "low"},
			target: Target{Dialect: "chat", Format: "effort", Google: true},
			want: `{"extra_body":{"google":{"thinking_config":{"thinking_budget":-1,` +
				`"include_thoughts":true}}}}`,
		},
		{
			name:   "switched off there",
			body:   `{"extra_body":{"google":{"thinking_config":{"thinking_budget":0}}}}`,
			target: Target{Dialect: "chat", Format: "effort", Google: true},
			want:   `{"reasoning_effort":"none"}`,
		},
		{
			name: "and going elsewhere",
			body: `{"extra_body":{"google":{"thinking_config":{"thinking_level":"high",` +
				`"include_thoughts":true},"cached_content":"c"}}}`, efforts: some,
			target: Target{Dialect: "chat", Format: "effort"},
			want:   `{"extra_body":{"google":{"cached_content":"c"}},"reasoning_effort":"high"}`,
		},
		{
			name:    "with nothing beside it",
			body:    `{"extra_body":{"google":{"thinking_config":{"thinking_level":"high"}}}}`,
			efforts: some, target: Target{Dialect: "chat"},
			want: `{"reasoning_effort":"high"}`,
		},
		{
			name: "nothing asked, and the model has a default",
			body: `{"model":"m"}`, efforts: map[string]string{"low": "low", "default": "low"},
			target: Target{Dialect: "chat"},
			want:   `{"model":"m","reasoning_effort":"low"}`,
		},
		{
			name: "the pipe leaves the client's spelling as it wrote it",
			body: `{"reasoning_effort":"high","thinking":{"type":"enabled"}}`, efforts: some,
			target: Target{Dialect: "chat"},
			want:   `{"reasoning_effort":"high","thinking":{"type":"enabled"}}`,
		},
		{
			name: "thinking asked for with no level is asked for at medium",
			body: `{"model":"m","reasoning":{"enabled":true}}`, efforts: some,
			target: Target{Dialect: "chat", Format: "effort"},
			want:   `{"model":"m","reasoning_effort":"high"}`,
		},
		{
			name: "the Responses API takes no switch, only a level",
			body: `{"model":"m","reasoning":{"enabled":true}}`, efforts: some,
			target: Target{Dialect: "responses"},
			want:   `{"model":"m","reasoning":{"effort":"high"}}`,
		},
		{
			name: "nor a budget",
			body: `{"model":"m","reasoning":{"max_tokens":30000}}`, efforts: some,
			target: Target{Dialect: "responses"},
			want:   `{"model":"m","reasoning":{"effort":"high"}}`,
		},
		{
			name: "nor Anthropic's spelling",
			body: `{"model":"m","thinking":{"type":"enabled","budget_tokens":30000}}`, efforts: some,
			target: Target{Dialect: "responses"},
			want:   `{"model":"m","reasoning":{"effort":"high"}}`,
		},
		{
			name: "nor Qwen's",
			body: `{"model":"m","enable_thinking":true}`, efforts: some,
			target: Target{Dialect: "responses"},
			want:   `{"model":"m","reasoning":{"effort":"high"}}`,
		},
		{
			name: "a spelling the dialect lacks goes from beside one it has",
			body: `{"model":"m","reasoning":{"effort":"high"},"enable_thinking":true}`, efforts: some,
			target: Target{Dialect: "responses"},
			want:   `{"model":"m","reasoning":{"effort":"high"}}`,
		},
		{
			name:    "and from inside the object it keeps",
			body:    `{"model":"m","reasoning":{"effort":"high","enabled":true,"max_tokens":9000}}`,
			efforts: some, target: Target{Dialect: "responses"},
			want: `{"model":"m","reasoning":{"effort":"high"}}`,
		},
		{
			name: "no room under the model's cap for the least budget",
			body: `{"max_tokens":500}`, target: Target{Dialect: "messages", Translated: true, MaxOutput: 1000},
			want: `{"max_tokens":500}`,
		},
		{
			name:    "no room under a cap for the least budget, on the pipe either",
			body:    `{"max_tokens":1024,"thinking":{"type":"enabled","budget_tokens":8000}}`,
			efforts: some, target: Target{Dialect: "messages"},
			want: `{"max_tokens":1024}`,
		},
		{
			name: "off, for a model that cannot stop thinking",
			body: `{"model":"m","enable_thinking":false}`, efforts: some,
			target: Target{Dialect: "chat", Format: "qwen"},
			want:   `{"model":"m","enable_thinking":true,"thinking_budget":4096}`,
		},
		{
			name: "a level changed mid-conversation is the model's on the pipe too",
			body: `{"input":[{"role":"user","content":"hi"},` +
				`{"type":"configuration_update","reasoning":{"effort":"xhigh"}}]}`,
			efforts: some, target: Target{Dialect: "responses"},
			want: `{"input":[{"role":"user","content":"hi"},` +
				`{"type":"configuration_update","reasoning":{"effort":"high"}}]}`,
		},
		{
			name: "and so are the levels it was at before",
			body: `{"reasoning":{"effort":"xhigh"},"input":[` +
				`{"type":"configuration_update","reasoning":{"effort":"xhigh"}},` +
				`{"type":"configuration_update","reasoning":{"effort":"high"}}]}`,
			efforts: some, target: Target{Dialect: "responses"},
			want: `{"reasoning":{"effort":"high"},"input":[` +
				`{"type":"configuration_update","reasoning":{"effort":"high"}},` +
				`{"type":"configuration_update","reasoning":{"effort":"high"}}]}`,
		},
		{
			name: "a change to none, for a model that cannot stop thinking",
			body: `{"reasoning":{"effort":"high"},"input":[` +
				`{"type":"configuration_update","reasoning":{"effort":"none"}}]}`,
			efforts: some, target: Target{Dialect: "responses"},
			want: `{"reasoning":{"effort":"high"},"input":[` +
				`{"type":"configuration_update","reasoning":{"effort":"low"}}]}`,
		},
		{
			name:    "a change of level, where the credential names the spelling",
			body:    `{"input":[{"type":"configuration_update","reasoning":{"effort":"xhigh"}}]}`,
			efforts: some, target: Target{Dialect: "responses", Format: "reasoning"},
			want: `{"input":[{"type":"configuration_update","reasoning":{"effort":"high"}}]}`,
		},
		{
			name: "no word of thinking, changed along the way or not",
			body: `{"reasoning":{"effort":"low"},"input":[{"role":"user","content":"hi"},` +
				`{"type":"configuration_update","reasoning":{"effort":"high"}}]}`,
			efforts: some, target: Target{Dialect: "responses", Format: "off"},
			want: `{"input":[{"role":"user","content":"hi"}]}`,
		},
		{
			name: "Anthropic's changes are the model's levels on the pipe",
			body: `{"output_config":{"effort":"xhigh"},"messages":[` +
				`{"role":"user","content":"hi"},` +
				`{"role":"system","content":[],"output_config":{"effort":"xhigh"}}]}`,
			efforts: some, target: Target{Dialect: "messages"},
			want: `{"output_config":{"effort":"high"},"messages":[{"role":"user","content":"hi"},` +
				`{"role":"system","content":[],"output_config":{"effort":"high"}}]}`,
		},
		{
			name: "and are gone for a model that is given a budget, but not the words beside them",
			body: `{"max_tokens":99,"messages":[{"role":"user","content":"hi"},` +
				`{"role":"system","content":[],"output_config":{"effort":"low"}},` +
				`{"role":"system","content":"Be brief.","output_config":{"effort":"low"}}]}`,
			target: Target{Dialect: "messages", Format: "budget"},
			want: `{"max_tokens":4195,"messages":[{"role":"user","content":"hi"},` +
				`{"role":"system","content":"Be brief."}],` +
				`"thinking":{"type":"enabled","budget_tokens":4096}}`,
		},
		{
			name:    "an effort beside thinking turned off is the model's",
			body:    `{"output_config":{"effort":"xhigh"},"thinking":{"type":"disabled"}}`,
			efforts: map[string]string{"none": "none", "low": "low", "high": "high"},
			target:  Target{Dialect: "messages"},
			want:    `{"output_config":{"effort":"high"},"thinking":{"type":"disabled"}}`,
		},
		{
			name: "and so is one it was changed to",
			body: `{"thinking":{"type":"disabled"},"messages":[` +
				`{"role":"system","content":[],"output_config":{"effort":"max"}}]}`,
			efforts: map[string]string{"none": "none", "low": "low", "high": "high"},
			target:  Target{Dialect: "messages"},
			want: `{"thinking":{"type":"disabled"},"messages":[` +
				`{"role":"system","content":[],"output_config":{"effort":"high"}}]}`,
		},
		{
			name:    "thinking switched on without a level is at the model's default",
			body:    `{"thinking":{"type":"adaptive","display":"omitted"}}`,
			efforts: map[string]string{"low": "low", "high": "high", "default": "low"},
			target:  Target{Dialect: "messages"},
			want: `{"thinking":{"type":"adaptive","display":"omitted"},` +
				`"output_config":{"effort":"low"}}`,
		},
		{
			name:    "and is not switched off by a default of none",
			body:    `{"thinking":{"type":"enabled"}}`,
			efforts: map[string]string{"none": "none", "high": "high", "default": "none"},
			target:  Target{Dialect: "chat", Format: "qwen"},
			want:    `{"enable_thinking":true,"thinking_budget":16384}`,
		},
		{
			name: "the Responses API takes no reasoning_effort, whoever sends it",
			body: `{"reasoning_effort":"high"}`, efforts: some, target: Target{Dialect: "responses"},
			want: `{"reasoning":{"effort":"high"}}`,
		},
		{
			name: "a level named loosely is written properly",
			body: `{"reasoning_effort":"Ultra"}`, target: Target{Dialect: "chat"},
			want: `{"reasoning_effort":"max"}`,
		},
		{
			name:    "and changes only a level the model does not have",
			body:    `{"output_config":{"effort":"medium","format":{"type":"json_schema"}},"thinking":{"type":"adaptive","display":"omitted"}}`,
			efforts: some, target: Target{Dialect: "messages", Format: "adaptive"},
			want: `{"output_config":{"effort":"high","format":{"type":"json_schema"}},"thinking":{"type":"adaptive","display":"omitted"}}`,
		},
		{
			name: "a budget beside an effort gives way where only adaptive is taken",
			body: `{"max_tokens":9000,"output_config":{"effort":"high"},` +
				`"thinking":{"type":"enabled","budget_tokens":8000}}`,
			efforts: some, target: Target{Dialect: "messages", Format: "adaptive"},
			want: `{"max_tokens":9000,"thinking":{"type":"adaptive","display":"summarized"},` +
				`"output_config":{"effort":"high"}}`,
		},
		{
			name: "a budget moves with its level",
			body: `{"max_tokens":50000,"thinking":{"type":"enabled","budget_tokens":8000}}`, efforts: some,
			target: Target{Dialect: "messages"},
			want:   `{"max_tokens":50000,"thinking":{"type":"enabled","budget_tokens":16384}}`,
		},
		{
			name: "but not past the request's own cap",
			body: `{"max_tokens":10000,"thinking":{"type":"enabled","budget_tokens":8000}}`, efforts: some,
			target: Target{Dialect: "messages"},
			want:   `{"max_tokens":10000,"thinking":{"type":"enabled","budget_tokens":9999}}`,
		},
		{
			name: "and stays when the level does",
			body: `{"max_tokens":50000,"thinking":{"type":"enabled","budget_tokens":20000}}`, efforts: some,
			target: Target{Dialect: "messages"},
			want:   `{"max_tokens":50000,"thinking":{"type":"enabled","budget_tokens":20000}}`,
		},
		{
			name:    "a set format replaces every other spelling",
			body:    `{"reasoning_effort":"high","reasoning":{"effort":"low","exclude":true},"enable_thinking":true}`,
			efforts: some, target: Target{Dialect: "chat", Format: "toggle"},
			want: `{"thinking":{"type":"enabled"},"reasoning_effort":"high"}`,
		},
		{
			name:    "Baseten's switch and llama.cpp's budget go where neither is known",
			body:    `{"chat_template_args":{"x":1,"enable_thinking":true},"reasoning_budget_tokens":20000}`,
			efforts: some, target: Target{Dialect: "chat", Format: "qwen"},
			want: `{"chat_template_args":{"x":1},"enable_thinking":true,"thinking_budget":20000}`,
		},
		{
			name: "off leaves no summary of the thinking either",
			body: `{"model":"m","reasoning":{"effort":"high","summary":"auto"}}`, efforts: some,
			target: Target{Dialect: "responses", Format: "off"},
			want:   `{"model":"m"}`,
		},
		{
			name: "toggle without a list of levels says only on",
			body: `{"reasoning_effort":"high"}`, target: Target{Dialect: "chat", Format: "toggle"},
			want: `{"thinking":{"type":"enabled"}}`,
		},
		{
			name: "off, as a toggle",
			body: `{"reasoning_effort":"none"}`, target: Target{Dialect: "chat", Format: "toggle"},
			want: `{"thinking":{"type":"disabled"}}`,
		},
		{
			name: "off, where the model cannot stop",
			body: `{"reasoning":{"enabled":false}}`, efforts: some, target: Target{Dialect: "chat", Format: "effort"},
			want: `{"reasoning_effort":"low"}`,
		},
		{
			name: "openrouter's object",
			body: `{"reasoning_effort":"xhigh"}`, target: Target{Dialect: "chat", Format: "reasoning"},
			want: `{"reasoning":{"effort":"xhigh"}}`,
		},
		{
			name: "qwen counts tokens",
			body: `{"reasoning_effort":"low"}`, target: Target{Dialect: "chat", Format: "qwen"},
			want: `{"enable_thinking":true,"thinking_budget":4096}`,
		},
		{
			name:   "a client's own count goes to an upstream that counts",
			body:   `{"max_tokens":9000,"enable_thinking":true,"thinking_token_budget":5000}`,
			target: Target{Dialect: "messages"},
			want:   `{"max_tokens":14000,"thinking":{"type":"enabled","budget_tokens":5000}}`,
		},
		{
			name:   "and stays where the client put it on the pipe, under the cap",
			body:   `{"max_tokens":3000,"thinking_token_budget":4096}`,
			target: Target{Dialect: "chat"},
			want:   `{"max_tokens":3000,"thinking_token_budget":2999}`,
		},
		{
			name: "a bare word stays one, at a level the model takes",
			body: `{"thinking":"medium"}`, efforts: some, target: Target{Dialect: "chat"},
			want: `{"thinking":"high"}`,
		},
		{
			name: "or is written for who takes one",
			body: `{"reasoning_effort":"high"}`, target: Target{Dialect: "chat", Format: "string"},
			want: `{"thinking":"high"}`,
		},
		{
			name:   "what else a template is told stays",
			body:   `{"chat_template_kwargs":{"x":1,"thinking":true,"reasoning_effort":"high"}}`,
			target: Target{Dialect: "responses"},
			want:   `{"chat_template_kwargs":{"x":1},"reasoning":{"effort":"high"}}`,
		},
		{
			name:   "a chat template is on or off",
			body:   `{"reasoning_effort":"none","chat_template_kwargs":{"x":1}}`,
			target: Target{Dialect: "chat", Format: "template"},
			want:   `{"chat_template_kwargs":{"x":1,"enable_thinking":false}}`,
		},
		{
			name: "with the level beside it for a model that lists its own",
			body: `{"reasoning_effort":"medium"}`, efforts: some,
			target: Target{Dialect: "chat", Format: "template"},
			want:   `{"chat_template_kwargs":{"enable_thinking":true},"reasoning_effort":"high"}`,
		},
		{
			name:   "and with the client's cap on thinking",
			body:   `{"reasoning_effort":"high","thinking_token_budget":3072}`,
			target: Target{Dialect: "chat", Format: "template"},
			want:   `{"thinking_token_budget":3072,"chat_template_kwargs":{"enable_thinking":true}}`,
		},
		{
			name:   "which goes to Anthropic as its budget",
			body:   `{"max_tokens":4096,"reasoning_effort":"high","thinking_token_budget":3072}`,
			target: Target{Dialect: "messages"},
			want:   `{"max_tokens":7168,"thinking":{"type":"enabled","budget_tokens":3072}}`,
		},
		{
			name:   "an upstream that takes no spelling gets none",
			body:   `{"reasoning_effort":"high","thinking":{"type":"enabled"}}`,
			target: Target{Dialect: "chat", Format: "off"},
			want:   `{}`,
		},
		{
			name: "a format the dialect has not gives way to its own",
			body: `{"reasoning_effort":"high"}`, target: Target{Dialect: "chat", Format: "adaptive"},
			want: `{"reasoning_effort":"high"}`,
		},
		{
			name: "translated to responses, with what the next turn replays",
			body: `{"model":"m"}`, target: Target{Dialect: "responses", Translated: true},
			want: `{"model":"m","reasoning":{"effort":"high","summary":"auto"},"include":["reasoning.encrypted_content"]}`,
		},
		{
			name:   "translated to messages: a budget, room for it, and no sampling",
			body:   `{"max_tokens":1000,"temperature":0.2,"top_k":5}`,
			target: Target{Dialect: "messages", Translated: true},
			want:   `{"max_tokens":17384,"thinking":{"type":"enabled","budget_tokens":16384}}`,
		},
		{
			name: "the budget shrinks under the model's cap",
			body: `{"max_tokens":1000}`, target: Target{Dialect: "messages", Translated: true, MaxOutput: 8192},
			want: `{"max_tokens":8192,"thinking":{"type":"enabled","budget_tokens":8191}}`,
		},
		{
			name:   "adaptive",
			body:   `{"max_tokens":1000,"top_p":0.9}`,
			target: Target{Dialect: "messages", Translated: true, Format: "adaptive"},
			want: `{"max_tokens":1000,"thinking":{"type":"adaptive","display":"summarized"},` +
				`"output_config":{"effort":"high"}}`,
		},
		{
			name:   "a forced tool goes without thinking",
			body:   `{"max_tokens":1000,"temperature":1,"tool_choice":{"type":"any"}}`,
			target: Target{Dialect: "messages", Translated: true, Format: "adaptive"},
			want:   `{"max_tokens":1000,"temperature":1,"tool_choice":{"type":"any"}}`,
		},
		{
			name: "and so does a conversation that cannot carry it",
			body: `{"max_tokens":1000}`, target: Target{Dialect: "messages", Translated: true, Mute: true},
			want: `{"max_tokens":1000}`,
		},
		{
			name:   "even the client's own",
			body:   `{"max_tokens":3000,"thinking":{"type":"enabled","budget_tokens":2000}}`,
			target: Target{Dialect: "messages", Mute: true},
			want:   `{"max_tokens":3000}`,
		},
		{
			name:   "off, for messages",
			body:   `{"max_tokens":1000,"temperature":0.2}`,
			target: Target{Dialect: "messages", Translated: true, Format: "adaptive"},
			want:   `{"max_tokens":1000,"temperature":0.2,"thinking":{"type":"disabled"}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := body(t, tt.body)

			// A translated body holds none of the client's spellings: what the client asked
			// is known apart. Here it asked for high, or for nothing where the case is off.
			in := Read(o)
			if tt.target.Translated {
				in = Intent{Level: "high"}
				if tt.name == "off, for messages" {
					in = Intent{Level: "none"}
				}
			}

			Apply(o, in, tt.efforts, tt.target)

			if got := string(o.Bytes()); got != tt.want {
				t.Errorf("\n got %s\nwant %s", got, tt.want)
			}
		})
	}
}
