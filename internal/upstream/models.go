package upstream

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/effort"
)

// Listed is a model as an upstream's own list describes it, as far as the list goes.
type Listed struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitzero"`
	Context   int      `json:"context,omitzero"`
	MaxOutput int      `json:"maxOutput,omitzero"`
	Efforts   []string `json:"efforts,omitempty"` // the reasoning levels it takes
	Kind      string   `json:"kind,omitzero"`     // as config.Meta has it; "" is chat, or unsaid

	// These are only ever in the catalogue.
	Input     []string     `json:"input,omitempty"`
	Output    []string     `json:"output,omitempty"`
	Reasoning bool         `json:"reasoning,omitzero"`
	Tools     bool         `json:"tools,omitzero"`
	Price     config.Price `json:"price,omitzero"`
}

// Models asks an http credential which models it has.
func Models(ctx context.Context, cr *config.Credential) ([]Listed, error) {
	if cr.Method != "http" {
		return nil, errors.New("only an http credential has a list of models to ask for")
	}

	path, anthropic := "/models", cr.APIs[0] == dialect.Messages
	if anthropic {
		path += "?limit=1000" // it hands out twenty at a time otherwise
	}

	req, err := newRequest(ctx, cr, http.MethodGet, path, nil, anthropic)
	if err != nil {
		return nil, err
	}

	res, err := send(req, cr, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}

	if res.StatusCode != http.StatusOK {
		said := dialect.ParseError(body).Message

		return nil, fmt.Errorf("the upstream answered %d %s", res.StatusCode, said)
	}

	return listed(body)
}

// listed reads a list of models in any of the shapes vendors give it: under data, under
// models, or bare; and each entry's limits under whichever name that vendor chose.
func listed(body []byte) ([]Listed, error) {
	var wrapped struct {
		Data   jsontext.Value `json:"data"`
		Models jsontext.Value `json:"models"`
	}

	list := jsontext.Value(body)
	if list.Kind() == '{' {
		_ = json.Unmarshal(body, &wrapped)
		list = wrapped.Data
		if list == nil {
			list = wrapped.Models
		}
	}

	var entries []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Type        string `json:"type"` // Together, LM Studio
		Kind        string `json:"kind"` // another gyrouter

		ContextLength int `json:"context_length"`   // OpenRouter, Kimi
		MaxInput      int `json:"max_input_tokens"` // Anthropic
		MaxModelLen   int `json:"max_model_len"`    // vLLM
		ContextWindow int `json:"context_window"`   // DeepSeek, Groq

		MaxTokens   int `json:"max_tokens"`        // Anthropic
		MaxOutput   int `json:"max_output_tokens"` // DeepSeek
		TopProvider struct {
			MaxCompletion int `json:"max_completion_tokens"`
		} `json:"top_provider"` // OpenRouter

		Capabilities struct {
			Effort   map[string]jsontext.Value `json:"effort"`
			Thinking struct {
				Types struct {
					Disabled struct {
						Supported bool `json:"supported"`
					} `json:"disabled"`
				} `json:"types"`
			} `json:"thinking"`
		} `json:"capabilities"` // Anthropic: a level is listed with "supported": true
		ThinkEfforts struct {
			Valid []string `json:"valid_efforts"`
		} `json:"think_efforts"` // Kimi
		Effort struct {
			Levels []string `json:"supported_levels"`
		} `json:"effort"` // DeepSeek, which leaves out none, though all its models take it
	}

	if err := json.Unmarshal(list, &entries); err != nil {
		return nil, errors.New("the upstream's answer is not a list of models")
	}

	out := make([]Listed, 0, len(entries))

	for _, e := range entries {
		m := Listed{
			ID:        e.ID,
			Name:      cmp.Or(e.DisplayName, e.Name),
			Context:   cmp.Or(e.ContextLength, e.MaxInput, e.MaxModelLen, e.ContextWindow),
			MaxOutput: cmp.Or(e.MaxTokens, e.TopProvider.MaxCompletion, e.MaxOutput),
			Efforts:   e.ThinkEfforts.Valid,
			Kind:      kindOf(e.ID, cmp.Or(e.Kind, e.Type)),
		}

		for _, level := range effort.Levels {
			var has struct {
				Supported bool `json:"supported"`
			}

			if v := e.Capabilities.Effort[level]; v.Kind() == '{' && json.Unmarshal(v, &has) == nil &&
				has.Supported {
				m.Efforts = append(m.Efforts, level)
			}
		}

		if len(e.Effort.Levels) > 0 {
			m.Efforts = append([]string{"none"}, e.Effort.Levels...)
		}

		// Levels listed without none are a model that cannot stop thinking.
		if e.Capabilities.Thinking.Types.Disabled.Supported && len(m.Efforts) > 0 &&
			!slices.Contains(m.Efforts, "none") {
			m.Efforts = slices.Insert(m.Efforts, 0, "none")
		}

		out = append(out, m)
	}

	slices.SortFunc(out, func(a, b Listed) int { return cmp.Compare(a.ID, b.ID) })

	return out, nil
}

// kindOf is what a listed model is for. Most lists do not say, OpenAI's among them, but the
// id often does.
func kindOf(id, said string) string {
	switch {
	case strings.HasPrefix(said, "embedding"):
		return "embedding"
	case said == "audio":
		return "speech"
	case said == "transcribe":
		return "transcription"
	}

	switch said {
	case "image", "speech", "transcription", "realtime", "moderation", "rerank", "video":
		return said
	}

	return config.KindNamed(id)
}

// Families folds the models that differ only in a trailing level, as gemini-helium-low …
// -xhigh, into one: gemini-helium-{effort}, with the levels found as its efforts. A target
// takes it as it is, and a request's level fills it in. A level met once, as o3-mini-high
// beside o3-mini, is a model of its own.
func Families(models []Listed) []Listed {
	found := map[string][]string{}
	for _, m := range models {
		if base, level := leveled(m.ID); level != "" {
			found[base] = append(found[base], level)
		}
	}

	var out []Listed
	folded := map[string]bool{}

	for _, m := range models {
		base, _ := leveled(m.ID)
		levels := found[base]

		if len(levels) < 2 {
			out = append(out, m)
			continue
		}

		if folded[base] {
			continue
		}
		folded[base] = true

		slices.SortFunc(levels, func(a, b string) int {
			return slices.Index(effort.Levels, a) - slices.Index(effort.Levels, b)
		})

		name, _ := effort.Named(m.Name)
		m.ID, m.Name, m.Efforts = base+"-{effort}", strings.TrimSpace(name), levels
		out = append(out, m)
	}

	return out
}

// leveled splits a model id that ends in a level, as gemini-helium-high; the level is ""
// when it ends in none.
func leveled(id string) (string, string) {
	i := strings.LastIndex(id, "-")
	if i < 0 || !slices.Contains(effort.Levels, id[i+1:]) {
		return id, ""
	}

	return id[:i], id[i+1:]
}
