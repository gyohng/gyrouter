package quirk

import (
	"reflect"
	"testing"

	"github.com/gyohng/gyrouter/internal/shallow"
)

func TestTeach(t *testing.T) {
	sent, _ := shallow.Parse([]byte(`{"model":"m","messages":[{"role":"assistant","content":"4",` +
		`"reasoning_content":"Easy.","name":"n","audio":{"id":"a"}}],"tools":[],"max_tokens":1,` +
		`"temperature":0.2,"seed":1,"prompt_cache_key":"k","stream_options":{},"reasoning_effort":"low",` +
		`"stop_sequences":["END"],"thread":{"type":"create"},"audio":{},"modalities":["text","audio"]}`))

	tests := []struct {
		name      string
		knows     Learned
		complaint string
		learns    Learned // what it knows afterwards; knows itself when the complaint teaches nothing
		what      string
	}{
		{
			name: "openai wants the cap under its new name",
			complaint: "Unsupported parameter: 'max_tokens' is not supported with this model. " +
				"Use 'max_completion_tokens' instead.",
			learns: Learned{MaxTokens: "max_completion_tokens"}, what: "maxTokens: max_completion_tokens",
		},
		{
			name:      "an older endpoint knows only the old one",
			complaint: "Unrecognized request argument supplied: max_completion_tokens",
			learns:    Learned{MaxTokens: "max_tokens"}, what: "maxTokens: max_tokens",
		},
		{
			name: "current claude takes adaptive thinking",
			complaint: `"thinking.type.enabled" is not supported for this model. Use ` +
				`"thinking.type.adaptive" and "output_config.effort" to control thinking behavior.`,
			learns: Learned{Thinking: "adaptive"}, what: "thinking: adaptive",
		},
		{
			name:      "an anthropic-compatible endpoint takes only a budget",
			knows:     Learned{Thinking: "adaptive"},
			complaint: "thinking.type: Input should be 'enabled' or 'disabled'",
			learns:    Learned{Thinking: "budget"}, what: "thinking: budget",
		},
		{
			name: "the levels a model has, from openai",
			complaint: "Unsupported value: 'reasoning_effort' does not support 'minimal' with this model. " +
				"Supported values are: 'low', 'medium', and 'high'. Check the docs.",
			learns: Learned{Levels: []string{"low", "medium", "high"}}, what: "levels: low medium high",
		},
		{
			name:      "and from anthropic",
			complaint: "output_config.effort: Input should be 'low', 'medium', 'high' or 'max'",
			learns:    Learned{Levels: []string{"low", "medium", "high", "max"}}, what: "levels: low medium high max",
		},
		{
			name: "and from ollama",
			complaint: `invalid reasoning value: 'xhigh' (must be "high", "medium", "low", "max", ` +
				`or "none")`,
			learns: Learned{Levels: []string{"high", "medium", "low", "max", "none"}},
			what:   "levels: high medium low max none",
		},
		{
			name:      "a level refused without a list",
			complaint: "Unsupported reasoning_effort 'xhigh' for this model",
			learns:    Learned{Levels: []string{"none", "minimal", "low", "medium", "high", "max"}},
			what:      "levels: none minimal low medium high max",
		},
		{
			name:      "and the next one",
			knows:     Learned{Levels: []string{"none", "minimal", "low", "medium", "high", "max"}},
			complaint: "Unsupported reasoning_effort 'max' for this model",
			learns:    Learned{Levels: []string{"none", "minimal", "low", "medium", "high"}},
			what:      "levels: none minimal low medium high",
		},
		{
			name:      "a level refused by Grok",
			complaint: "This model does not support `reasoning_effort` value `none`.",
			learns:    Learned{Levels: []string{"minimal", "low", "medium", "high", "xhigh", "max"}},
			what:      "levels: minimal low medium high xhigh max",
		},
		{
			name: "no developer role",
			complaint: "Invalid value: 'developer'. Supported values are: 'system', 'assistant', " +
				"'user', 'function', and 'tool'.",
			learns: Learned{NoDeveloper: true}, what: "noDeveloper",
		},
		{
			name:      "a system message further on",
			complaint: "System message must be at the beginning.",
			learns:    Learned{SystemFirst: true}, what: "later system messages as the user's",
		},
		{
			name: "a lower output cap, from anthropic",
			complaint: "max_tokens: 100000 > 64000, which is the maximum allowed number of output " +
				"tokens for claude-haiku-5-5",
			learns: Learned{MaxOutput: 64000}, what: "cap 64000",
		},
		{
			name: "and from openai",
			complaint: "max_tokens is too large: 100000. This model supports at most 16384 " +
				"completion tokens, whereas you provided 100000.",
			learns: Learned{MaxOutput: 16384}, what: "cap 16384",
		},
		{
			name: "only the default temperature",
			complaint: "Unsupported value: 'temperature' does not support 0.2 with this model. " +
				"Only the default (1) value is supported.",
			learns: Learned{Drop: []string{"temperature"}}, what: "drops temperature",
		},
		{
			name:      "a parameter it has never heard of",
			knows:     Learned{Drop: []string{"temperature"}},
			complaint: "Unknown parameter: 'prompt_cache_key'.",
			learns:    Learned{Drop: []string{"temperature", "prompt_cache_key"}}, what: "drops prompt_cache_key",
		},
		{
			name:      "pydantic's way of saying so, and only the top level goes",
			complaint: "stream_options.include_usage: Extra inputs are not permitted",
			learns:    Learned{Drop: []string{"stream_options"}}, what: "drops stream_options",
		},
		{
			name:      "cerebras's",
			complaint: "seed: property 'seed' is unsupported",
			learns:    Learned{Drop: []string{"seed"}}, what: "drops seed",
		},
		{
			name: "a field of a message, from cerebras",
			complaint: "messages.1.assistant.reasoning_content: property " +
				"'messages.1.assistant.reasoning_content' is unsupported",
			learns: Learned{DropSaid: []string{"reasoning_content"}},
			what:   "drops reasoning_content of messages",
		},
		{
			name: "from groq",
			complaint: "'messages.1' : for 'role:assistant' the following must be satisfied" +
				"[('messages.1' : property 'reasoning_content' is unsupported)]",
			learns: Learned{DropSaid: []string{"reasoning_content"}},
			what:   "drops reasoning_content of messages",
		},
		{
			name:      "and from openai, beside another",
			knows:     Learned{DropSaid: []string{"reasoning_content"}},
			complaint: "Unknown parameter: 'messages[1].name'.",
			learns:    Learned{DropSaid: []string{"reasoning_content", "name"}},
			what:      "drops name of messages",
		},
		{
			name:      "python's",
			complaint: "Completions.create() got an unexpected keyword argument 'reasoning_effort'",
			learns:    Learned{Drop: []string{"reasoning_effort"}}, what: "drops reasoning_effort",
		},
		{
			name:      "thinking from another account, for this request only",
			complaint: "messages.1.content.0: Invalid `signature` in `thinking` block",
			learns:    Learned{NoThinking: true},
			what:      "thinking stripped: its signature belongs to another account",
		},

		{
			name: "and as openai says it",
			complaint: "The encrypted content for item rs_1 could not be verified. Reason: " +
				"Encrypted content could not be decrypted or parsed.",
			learns: Learned{NoThinking: true},
			what:   "thinking stripped: its signature belongs to another account",
		},
		{
			name: "and grok",
			complaint: "Could not decrypt the provided encrypted_content. Ensure the value is the " +
				"unmodified encrypted_content from a previous response.",
			learns: Learned{NoThinking: true},
			what:   "thinking stripped: its signature belongs to another account",
		},

		{
			name:      "deepseek's forced tool",
			complaint: "Thinking mode does not support this tool_choice",
			learns:    Learned{FreeTools: true}, what: "freeTools: a forced tool goes without thinking",
		},
		{
			name:      "kimi's",
			complaint: "tool_choice 'required' is incompatible with thinking enabled",
			learns:    Learned{FreeTools: true}, what: "freeTools: a forced tool goes without thinking",
		},
		{
			name: "qwen's",
			complaint: "The tool_choice parameter does not support being set to required or object " +
				"in thinking mode.",
			learns: Learned{FreeTools: true}, what: "freeTools: a forced tool goes without thinking",
		},
		{
			name:      "deepseek's thinking, wanted back",
			complaint: "The `reasoning_content` in the thinking mode must be passed back to the API.",
			learns:    Learned{Thoughts: true}, what: "thoughts: every reply goes back with its thinking",
		},
		{
			name: "and kimi's",
			complaint: "thinking is enabled but reasoning_content is missing in assistant tool call " +
				"message at index 2",
			learns: Learned{Thoughts: true}, what: "thoughts: every reply goes back with its thinking",
		},
		{
			name:      "mistral's tool call ids",
			complaint: "Tool call id was call_abc_123 but must be a-z, A-Z, 0-9, with a length of 9.",
			learns:    Learned{ShortCalls: true}, what: "shortCalls: tool call ids of nine characters",
		},

		{
			name: "openai's, which only have to be shorter",
			complaint: "Invalid 'messages[1].tool_calls[0].id': string too long. Expected a string " +
				"with maximum length 64, but got a string with length 69 instead.",
			learns: Learned{ShortCalls: true}, what: "shortCalls: tool call ids of nine characters",
		},
		{
			name: "or of a result alone",
			complaint: "Invalid 'messages[2].tool_call_id': string too long. Expected a string " +
				"with maximum length 40, but got a string with length 69 instead.",
			learns: Learned{ShortCalls: true}, what: "shortCalls: tool call ids of nine characters",
		},
		{
			name:      "the cap as deepseek gives it",
			complaint: "Invalid max_tokens value, the valid range of max_tokens is [1, 8192]",
			learns:    Learned{MaxOutput: 8192}, what: "cap 8192",
		},
		{
			name:      "as qwen does",
			complaint: "Range of max_tokens should be [1, 8192]",
			learns:    Learned{MaxOutput: 8192}, what: "cap 8192",
		},
		{
			name: "as groq does",
			complaint: "`max_tokens` must be less than or equal to `8192`, the maximum value for " +
				"`max_tokens` is less than the `context_window` for this model",
			learns: Learned{MaxOutput: 8192}, what: "cap 8192",
		},
		{
			name: "as openai does, which is no word against the name",
			complaint: "Invalid 'max_completion_tokens': integer above maximum value. Expected a " +
				"value <= 128000, but got 200000 instead.",
			learns: Learned{MaxOutput: 128000}, what: "cap 128000",
		},
		{name: "what decides the answer is never dropped", complaint: "tools.0.strict: Extra inputs are not permitted"},
		{name: "nor what a message says", complaint: "Invalid value: messages[0].content"},
		{name: "nor is the model", complaint: "The model 'x' is not supported"},
		{name: "nor are stop sequences", complaint: "stop_sequences: Extra inputs are not permitted"},
		{name: "a lesson already learned teaches nothing", knows: Learned{Drop: []string{"seed"}},
			complaint: "Unknown parameter: 'seed'."},
		{name: "an overflow is not a cap",
			complaint: "prompt is too long: 210000 tokens > 200000 maximum"},
		{name: "nor is the room a long conversation has left",
			complaint: "max_tokens must be at most 30, as the context has 8162 of 8192 tokens taken"},
		{name: "nor is a complaint about the conversation",
			complaint: "messages: roles must alternate between user and assistant"},
		{name: "a feature it lacks is not a parameter", complaint: "This model does not support image input"},
		{name: "nor is a thread", complaint: "thread: Extra inputs are not permitted"},
		{name: "nor is audio", complaint: "Unknown parameter: 'audio'."},
		{name: "nor what asks for it", complaint: "Unknown parameter: 'modalities'."},
		{name: "nor an answer in it", complaint: "messages.0.audio: property 'messages.0.audio' is unsupported"},
		{name: "nor is a word that was never sent", complaint: "'o3' does not support streaming"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, what, ok := tt.knows.Teach(tt.complaint, sent)

			want := tt.learns
			if tt.what == "" {
				want = tt.knows
			}

			if !reflect.DeepEqual(got, want) || what != tt.what || ok != (tt.what != "") {
				t.Errorf("learned %+v, %q\n   want %+v, %q", got, what, want, tt.what)
			}
		})
	}
}

func TestTextAlone(t *testing.T) {
	sent, _ := shallow.Parse([]byte(`{"modalities":["text"]}`))

	if _, what, _ := (Learned{}).Teach("Unknown parameter: 'modalities'.", sent); what != "drops modalities" {
		t.Errorf("learned %q", what)
	}
}
