package upstream

import (
	"fmt"
	"testing"
)

// Each list is cut from what the vendor's /models answered.
func TestListed(t *testing.T) {
	tests := []struct {
		name, body string
		want       []Listed
	}{
		{
			name: "Anthropic",
			body: `{"data":[{"type":"model","id":"claude-haiku-5-5","display_name":"Claude Haiku 5.5",` +
				`"max_input_tokens":200000,"max_tokens":64000,"capabilities":{"effort":{"supported":true,` +
				`"low":{"supported":true},"medium":{"supported":true},"max":{"supported":false}}}}],` +
				`"has_more":false}`,
			want: []Listed{{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5",
				Context: 200000, MaxOutput: 64000, Efforts: []string{"low", "medium"}}},
		},
		{
			name: "Anthropic, where thinking can be switched off",
			body: `{"data":[{"id":"claude-opus-5","capabilities":{"effort":{"low":{"supported":true}},` +
				`"thinking":{"types":{"disabled":{"supported":true}}}}},` +
				`{"id":"claude-opus-5-6","capabilities":{"effort":{"low":{"supported":true}},` +
				`"thinking":{"types":{"disabled":{"supported":false}}}}}]}`,
			want: []Listed{{ID: "claude-opus-5", Efforts: []string{"none", "low"}},
				{ID: "claude-opus-5-6", Efforts: []string{"low"}}},
		},
		{
			name: "OpenAI, which says nothing but the name",
			body: `{"object":"list","data":[{"id":"gpt-5.4-mini","object":"model","owned_by":"system"},` +
				`{"id":"gpt-5.4","object":"model"}]}`,
			want: []Listed{{ID: "gpt-5.4"}, {ID: "gpt-5.4-mini"}},
		},
		{
			name: "Kimi",
			body: `{"data":[{"id":"kimi-for-coding","display_name":"K2.8 Preview","context_length":1048576,` +
				`"think_efforts":{"support":true,"valid_efforts":["low","high","max"]}}]}`,
			want: []Listed{{ID: "kimi-for-coding", Name: "K2.8 Preview",
				Context: 1048576, Efforts: []string{"low", "high", "max"}}},
		},
		{
			name: "DeepSeek",
			body: `{"data":[{"id":"deepseek-flash","name":"DeepSeek-V4.1-Flash","context_window":1048576,` +
				`"max_output_tokens":393216,"effort":{"supported_levels":["low","high","max"],` +
				`"default_level":"high"}}]}`,
			want: []Listed{{ID: "deepseek-flash", Name: "DeepSeek-V4.1-Flash",
				Context: 1048576, MaxOutput: 393216, Efforts: []string{"none", "low", "high", "max"}}},
		},
		{
			name: "OpenRouter",
			body: `{"data":[{"id":"z-ai/glm-5.3","name":"Z.ai: GLM 5.3","context_length":200000,` +
				`"top_provider":{"max_completion_tokens":65536}}]}`,
			want: []Listed{{ID: "z-ai/glm-5.3", Name: "Z.ai: GLM 5.3",
				Context: 200000, MaxOutput: 65536}},
		},
		{
			name: "vLLM",
			body: `{"object":"list","data":[{"id":"qwen","max_model_len":262144,"parent":null}]}`,
			want: []Listed{{ID: "qwen", Context: 262144}},
		},
		{
			name: "what a model is for, said or in its id",
			body: `[{"id":"bge","type":"embedding"},{"id":"flux","type":"image"},` +
				`{"id":"qwen","type":"chat"},{"id":"text-embedding-3-small"},` +
				`{"id":"voice","type":"model","kind":"speech"},{"id":"sonic","type":"audio"},` +
				`{"id":"parakeet","type":"transcribe"},{"id":"guard","type":"moderation"}]`,
			want: []Listed{
				{ID: "bge", Kind: "embedding"}, {ID: "flux", Kind: "image"},
				{ID: "guard", Kind: "moderation"}, {ID: "parakeet", Kind: "transcription"},
				{ID: "qwen"}, {ID: "sonic", Kind: "speech"},
				{ID: "text-embedding-3-small", Kind: "embedding"}, {ID: "voice", Kind: "speech"},
			},
		},
		{
			name: "a bare list",
			body: `[{"id":"b"},{"id":"a"}]`,
			want: []Listed{{ID: "a"}, {ID: "b"}},
		},
		{
			name: "under models",
			body: `{"models":[{"id":"a"}]}`,
			want: []Listed{{ID: "a"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := listed([]byte(tt.body))
			if err != nil || fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("got %+v, %v\nwant %+v", got, err, tt.want)
			}
		})
	}

	if _, err := listed([]byte(`{"error":"no"}`)); err == nil {
		t.Error("an answer that is no list was read as one")
	}
}

// Cut from what `agy models` listed.
func TestFamilies(t *testing.T) {
	models := []Listed{
		{ID: "gemini-helium-high", Name: "Gemini Helium (High)"},
		{ID: "gemini-helium-low", Name: "Gemini Helium (Low)"},
		{ID: "gemini-pro-orchestrator", Name: "Orchestrator (Carbon)"},
		{ID: "gemini-helium-xhigh", Name: "Gemini Helium (XHigh)"},
		{ID: "o3-mini-high"},
	}

	want := []Listed{
		{ID: "gemini-helium-{effort}", Name: "Gemini Helium", Efforts: []string{"low", "high", "xhigh"}},
		{ID: "gemini-pro-orchestrator", Name: "Orchestrator (Carbon)"},
		{ID: "o3-mini-high"},
	}

	if got := Families(models); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
