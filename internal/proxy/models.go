package proxy

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// entry is a model as /v1/models reports it: a superset in which the clients of OpenAI,
// Anthropic, OpenRouter, Groq and vLLM each find the fields they read. OpenAI itself says
// nothing of a model's context, and everyone else calls it something else.
type entry struct {
	ID        string `json:"id"`
	Object    string `json:"object"`
	Type      string `json:"type"`
	Created   int64  `json:"created"`
	CreatedAt string `json:"created_at"`
	OwnedBy   string `json:"owned_by"`

	Name        string `json:"name,omitzero"`
	DisplayName string `json:"display_name,omitzero"`
	Kind        string `json:"kind,omitzero"` // as config.Meta has it

	ContextLength       int `json:"context_length,omitzero"`
	ContextWindow       int `json:"context_window,omitzero"`
	MaxInputTokens      int `json:"max_input_tokens,omitzero"`
	MaxModelLen         int `json:"max_model_len,omitzero"`
	MaxOutputTokens     int `json:"max_output_tokens,omitzero"`
	MaxCompletionTokens int `json:"max_completion_tokens,omitzero"`
	MaxTokens           int `json:"max_tokens,omitzero"`

	TopProvider topProvider `json:"top_provider,omitzero"`

	Architecture   *architecture     `json:"architecture,omitzero"`
	Capabilities   map[string]any    `json:"capabilities,omitempty"`
	ThinkingLevels []string          `json:"thinking_levels,omitempty"`
	Parameters     []string          `json:"supported_parameters"`
	Pricing        map[string]string `json:"pricing,omitempty"`
}

type topProvider struct {
	Context   int `json:"context_length,omitzero"`
	MaxOutput int `json:"max_completion_tokens,omitzero"`
}

type architecture struct {
	Input  []string `json:"input_modalities,omitempty"`
	Output []string `json:"output_modalities,omitempty"`
}

type supported struct {
	Supported bool `json:"supported"`
}

func describe(cfg *config.Config, m *config.Model) jsontext.Value {
	meta, efforts := cfg.Described(m)

	folder := "gyrouter"
	if i := strings.LastIndex(m.ID, "/"); i > 0 {
		folder = m.ID[:i]
	}

	e := entry{
		ID:        m.ID,
		Object:    "model",
		Type:      "model",
		Created:   m.Created,
		CreatedAt: time.Unix(m.Created, 0).UTC().Format(time.RFC3339),
		OwnedBy:   folder,

		Name:        meta.Name,
		DisplayName: meta.Name,
		Kind:        cfg.Kind(m),

		ContextLength:       meta.Context,
		ContextWindow:       meta.Context,
		MaxInputTokens:      meta.Context,
		MaxModelLen:         meta.Context,
		MaxOutputTokens:     meta.MaxOutput,
		MaxCompletionTokens: meta.MaxOutput,
		MaxTokens:           meta.MaxOutput,
		TopProvider:         topProvider{meta.Context, meta.MaxOutput},

		Capabilities: map[string]any{},
		Parameters:   []string{"max_tokens", "temperature", "top_p", "stop"},
		Pricing:      map[string]string{},
	}

	if len(meta.Input)+len(meta.Output) > 0 {
		e.Architecture = &architecture{Input: meta.Input, Output: meta.Output}
	}

	if slices.Contains(meta.Input, "image") {
		e.Capabilities["image_input"] = supported{true}
	}

	if slices.Contains(meta.Input, "file") {
		e.Capabilities["pdf_input"] = supported{true}
	}

	if meta.Tools {
		e.Parameters = append(e.Parameters, "tools", "tool_choice")
	}

	if meta.Reasoning {
		e.Capabilities["thinking"] = supported{true}
		e.Parameters = append(e.Parameters, "reasoning")
	}

	levels := map[string]any{"supported": true}

	for _, level := range effort.Levels {
		if _, listed := efforts[level]; listed {
			e.ThinkingLevels = append(e.ThinkingLevels, level)
			levels[level] = supported{true}
		}
	}

	if len(e.ThinkingLevels) > 0 {
		e.Capabilities["effort"] = levels
	}

	// OpenRouter prices a single token, as text.
	for name, perMillion := range map[string]float64{
		"prompt": meta.Price.Input, "completion": meta.Price.Output,
		"input_cache_read": meta.Price.CacheRead, "input_cache_write": meta.Price.CacheWrite,
	} {
		if perMillion != 0 {
			e.Pricing[name] = strconv.FormatFloat(perMillion/1e6, 'f', -1, 64)
		}
	}

	out, _ := json.Marshal(e, json.Deterministic(true))
	if len(meta.Extra) == 0 {
		return out
	}

	// The operator's own fields go in last, so they can add to any of the above or replace it.
	extra, _ := json.Marshal(meta.Extra, json.Deterministic(true))
	o, _ := shallow.Parse(out)
	o.Merge(extra)

	return o.Bytes()
}

// models lists what the key may use, or describes one model.
func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	ep := endpoints[0]
	cfg := s.Config.Snapshot()

	k := key(r, cfg)
	if k == nil {
		unauthorized(w, r, ep, cfg)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	if id := r.PathValue("id"); id != "" {
		m := cfg.Model(id)
		if m == nil || !k.Allows(m.ID) {
			f := noModel(cfg, k, id)
			refuse(w, ep, f.Status, f.Type, f.Code, f.Message)

			return
		}

		w.Write(describe(cfg, m))

		return
	}

	list := struct {
		Object  string           `json:"object"`
		Data    []jsontext.Value `json:"data"`
		HasMore bool             `json:"has_more"`
		FirstID string           `json:"first_id,omitzero"`
		LastID  string           `json:"last_id,omitzero"`
	}{Object: "list", Data: []jsontext.Value{}}

	for i := range cfg.Models {
		m := &cfg.Models[i]
		if m.Hidden || !k.Allows(m.ID) {
			continue
		}

		list.Data = append(list.Data, describe(cfg, m))
		list.LastID = m.ID

		if list.FirstID == "" {
			list.FirstID = m.ID
		}
	}

	json.MarshalWrite(w, list)
}
