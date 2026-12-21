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

		ContextLength int `json:"context_length"`   // OpenRouter, Kimi
		MaxInput      int `json:"max_input_tokens"` // Anthropic
		MaxModelLen   int `json:"max_model_len"`    // vLLM

		MaxTokens   int `json:"max_tokens"` // Anthropic
		TopProvider struct {
			MaxCompletion int `json:"max_completion_tokens"`
		} `json:"top_provider"` // OpenRouter

		Capabilities struct {
			Effort map[string]jsontext.Value `json:"effort"`
		} `json:"capabilities"` // Anthropic: a level is listed with "supported": true
		ThinkEfforts struct {
			Valid []string `json:"valid_efforts"`
		} `json:"think_efforts"` // Kimi
	}

	if err := json.Unmarshal(list, &entries); err != nil {
		return nil, errors.New("the upstream's answer is not a list of models")
	}

	out := make([]Listed, 0, len(entries))

	for _, e := range entries {
		m := Listed{
			ID:        e.ID,
			Name:      cmp.Or(e.DisplayName, e.Name),
			Context:   cmp.Or(e.ContextLength, e.MaxInput, e.MaxModelLen),
			MaxOutput: cmp.Or(e.MaxTokens, e.TopProvider.MaxCompletion),
			Efforts:   e.ThinkEfforts.Valid,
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

		out = append(out, m)
	}

	slices.SortFunc(out, func(a, b Listed) int { return cmp.Compare(a.ID, b.ID) })

	return out, nil
}
