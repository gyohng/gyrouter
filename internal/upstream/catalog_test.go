package upstream

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gyohng/gyrouter/internal/config"
)

const catalogue = `{
	"openai": {"models": {"gpt-6-luna": {"id":"gpt-6-luna","name":"GPT-6 Luna",
		"canonical_model_id":"openai/gpt-6-luna","reasoning":true,"tool_call":true,
		"reasoning_options":[{"type":"effort","values":["high","low"]}],
		"modalities":{"input":["text","pdf"],"output":["text"]},
		"limit":{"context":400000,"output":128000},"cost":{"input":0.1,"output":0.5}}}},
	"zai": {"api":"https://api.z.ai/api/paas/v4","models": {"glm-5.3": {"id":"glm-5.3",
		"canonical_model_id":"zai/glm-5.3","reasoning":true,
		"reasoning_options":[{"type":"toggle"},{"type":"effort","values":["max"]}],
		"limit":{"context":1000000},"cost":{"input":1.4}}}},
	"zai-coding-plan": {"api":"https://api.z.ai/api/coding/paas/v4","models": {"glm-5.3": {
		"id":"glm-5.3","canonical_model_id":"zai/glm-5.3","limit":{"context":200000}}}},
	"anthropic": {"models": {
		"claude-opus-9": {"id":"claude-opus-9","name":"Claude Opus 9","release_date":"2027-02-01",
			"limit":{"context":1000000}},
		"claude-opus-8-5": {"id":"claude-opus-8-5","release_date":"2026-08-01","limit":{"context":200000}},
		"claude-haiku-9": {"id":"claude-haiku-9","release_date":"2027-03-01","limit":{"context":5000}}}},
	"reseller": {"api":"https://sells.example/v1","models": {"gpt-6-luna": {"id":"openai/gpt-6-luna",
		"canonical_model_id":"openai/gpt-6-luna","limit":{"context":100000},"cost":{"input":9}}}}
}`

func TestDescribe(t *testing.T) {
	fetched := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched++
		io.WriteString(w, catalogue)
	}))
	defer srv.Close()

	luna := Listed{ID: "gpt-6-luna", Name: "GPT-6 Luna", Context: 400000, MaxOutput: 128000,
		Efforts: []string{"low", "high"}, Input: []string{"text", "file"}, Output: []string{"text"},
		Reasoning: true, Tools: true, Price: config.Price{Input: 0.1, Output: 0.5}}

	release := luna
	release.ID = "gpt-6-luna-2026-10-01"

	elsewhere := luna
	elsewhere.ID, elsewhere.Price = "openai/gpt-6-luna", config.Price{}

	said := luna
	said.Name, said.Context, said.Efforts = "Ours", 1000, []string{"max"}

	tests := []struct {
		name, url string
		in, want  Listed
	}{
		{"its own vendor", "https://api.openai.com/v1", Listed{ID: "gpt-6-luna"}, luna},
		{"a release of it", "https://api.openai.com/v1", Listed{ID: "gpt-6-luna-2026-10-01"}, release},
		{"what the upstream said stays", "https://api.openai.com/v1",
			Listed{ID: "gpt-6-luna", Name: "Ours", Context: 1000, Efforts: []string{"max"}}, said},
		{"a vendor unheard of: as the maker has it, with no price", "http://localhost:1234/v1",
			Listed{ID: "openai/gpt-6-luna"}, elsewhere},
		{"a vendor that sells it", "https://sells.example/v1", Listed{ID: "openai/gpt-6-luna"},
			Listed{ID: "openai/gpt-6-luna", Context: 100000, Price: config.Price{Input: 9}}},
		{"a plan on the vendor's host", "https://api.z.ai/api/coding/paas/v4", Listed{ID: "glm-5.3"},
			Listed{ID: "glm-5.3", Context: 200000}},
		{"the vendor, by its host alone, and thinking that can be off", "https://api.z.ai/v9",
			Listed{ID: "GLM-5.3"}, Listed{ID: "GLM-5.3", Context: 1000000, Reasoning: true,
				Efforts: []string{"none", "max"}, Price: config.Price{Input: 1.4}}},
		{"nobody's", "https://api.openai.com/v1", Listed{ID: "secret"}, Listed{ID: "secret"}},
	}

	c := &Catalog{URL: srv.URL}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := []Listed{tt.in}

			err := c.Describe(t.Context(), &config.Credential{Method: "http", BaseURL: tt.url}, got)
			if err != nil || fmt.Sprint(got[0]) != fmt.Sprint(tt.want) {
				t.Errorf("got  %+v, %v\nwant %+v", got[0], err, tt.want)
			}
		})
	}

	// A CLI takes the levels it names itself.
	cli := []Listed{{ID: "gpt-6-luna"}, {ID: "gpt-6-luna-low"}}
	if err := c.Describe(t.Context(), &config.Credential{Method: "cli"}, cli); err != nil ||
		cli[0].Context != 400000 || len(cli[0].Efforts) != 0 ||
		cli[1].Context != 400000 || cli[1].Name != "" {
		t.Errorf("through a CLI: %+v, %v", cli, err)
	}

	// Claude Code runs the newest of a family for the family's name.
	claude := []Listed{{ID: "opus"}, {ID: "nobody"}}
	cr := &config.Credential{Method: "cli", Driver: "claude"}
	if err := c.Describe(t.Context(), cr, claude); err != nil ||
		claude[0].Context != 1000000 || claude[0].Name != "" || claude[1].Context != 0 {
		t.Errorf("through Claude Code: %+v, %v", claude, err)
	}

	if fetched != 1 {
		t.Errorf("fetched %d times", fetched)
	}
}
