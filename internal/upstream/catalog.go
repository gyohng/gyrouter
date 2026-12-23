package upstream

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/effort"
)

// Catalog is models.dev, an open list of what vendors' models take, give and cost. It fills in
// what an upstream's own list leaves out, which for most is all but the names. It is fetched
// when first asked for, and again once a day old.
type Catalog struct {
	URL string // "" for none

	mu      sync.Mutex
	vendors map[string]vendor
	homes   map[string]*entry // each model as its maker has it, by bare name
	at      time.Time
}

type vendor struct {
	API    string            `json:"api"`
	Models map[string]*entry `json:"models"`
}

type entry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Canonical string `json:"canonical_model_id"` // "<maker>/<model>"
	Released  string `json:"release_date"`       // 2026-10-07

	Reasoning bool `json:"reasoning"`
	Tools     bool `json:"tool_call"`
	Options   []struct {
		Type   string   `json:"type"` // effort | toggle | budget_tokens
		Values []string `json:"values"`
	} `json:"reasoning_options"`

	Modalities struct {
		Input  []string `json:"input"`
		Output []string `json:"output"`
	} `json:"modalities"`
	Limit struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"limit"`
	Cost struct {
		Input      float64 `json:"input"`
		Output     float64 `json:"output"`
		CacheRead  float64 `json:"cache_read"`
		CacheWrite float64 `json:"cache_write"`
	} `json:"cost"`
}

// hosts are the vendors whose address the catalogue leaves out.
var hosts = map[string]string{
	"api.anthropic.com": "anthropic", "api.openai.com": "openai", "api.x.ai": "xai",
	"generativelanguage.googleapis.com": "google", "api.groq.com": "groq",
	"api.cerebras.ai": "cerebras", "api.mistral.ai": "mistral", "api.together.xyz": "togetherai",
}

// dated is a release: gpt-4.1-2025-04-14, claude-haiku-4-5-20251001.
var dated = regexp.MustCompile(`-20\d\d-?\d\d-?\d\d$`)

// Describe fills in what is not said of a credential's models. A price is only the
// credential's own vendor's: the same model costs something else elsewhere, and nothing on
// one's own machine.
func (c *Catalog) Describe(ctx context.Context, cr *config.Credential, models []Listed) error {
	if c.URL == "" {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if time.Since(c.at) > 24*time.Hour {
		if err := c.fetch(ctx); err != nil && c.vendors == nil {
			return fmt.Errorf("models.dev: %w", err)
		}
	}

	own := map[string]*entry{}
	for _, e := range c.vendors[c.vendor(cr.BaseURL)].Models {
		own[bare(e.ID)] = e
	}

	for i := range models {
		m := &models[i]
		name := bare(strings.TrimSuffix(m.ID, "-{effort}"))
		undated := dated.ReplaceAllString(name, "")

		e, isOwn := cmp.Or(own[name], own[undated]), true
		if e == nil {
			e, isOwn = cmp.Or(c.homes[name], c.homes[undated]), false
		}

		if e == nil && cr.Driver == "claude" {
			e = c.newest(name)
		}

		if e == nil && cr.Method != "http" {
			e = c.leveled(name)
		}

		if e == nil {
			e = &entry{}
		}

		m.fill(e, cr.Method == "http")

		if isOwn {
			m.Price = config.Price(e.Cost)
		}
	}

	return nil
}

// newest is the last released of a family of Claude's, which is what Claude Code runs for the
// family's name: opus. It goes by that name still when there is a newer one.
func (c *Catalog) newest(family string) *entry {
	var last entry
	for id, e := range c.vendors["anthropic"].Models {
		if strings.HasPrefix(id, "claude-"+family+"-") && e.Released > last.Released {
			last = *e
		}
	}

	last.Name = ""

	return &last
}

// leveled is the model behind one that an agent has for each effort: gemini-3-pro-low. It keeps
// a name of its own, to be told from the others.
func (c *Catalog) leveled(name string) *entry {
	for _, l := range effort.Levels {
		base, isLeveled := strings.CutSuffix(name, "-"+l)

		if e := c.homes[base]; isLeveled && e != nil {
			own := *e
			own.Name = ""

			return &own
		}
	}

	return nil
}

func (c *Catalog) fetch(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return err
	}

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("answered %d", res.StatusCode)
	}

	vendors := map[string]vendor{}
	if err := json.UnmarshalRead(res.Body, &vendors); err != nil {
		return err
	}

	homes := map[string]*entry{}
	for id, v := range vendors {
		for _, e := range v.Models {
			if strings.HasPrefix(e.Canonical, id+"/") {
				homes[bare(e.ID)] = e
			}
		}
	}

	c.vendors, c.homes, c.at = vendors, homes, time.Now()

	return nil
}

// vendor is whose models an address serves. A vendor may have a plan beside its API on the
// same host: the one whose address it is, is meant.
func (c *Catalog) vendor(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return ""
	}

	if id := hosts[u.Host]; id != "" {
		return id
	}

	var exact, here []string
	for id, v := range c.vendors {
		if v.API == baseURL {
			exact = append(exact, id)
		} else if api, err := url.Parse(v.API); err == nil && api.Host == u.Host {
			here = append(here, id)
		}
	}

	if len(exact) > 0 {
		here = exact
	}

	if len(here) == 0 {
		return ""
	}

	return slices.Min(here) // a plan goes by its vendor's name and more: minimax-coding-plan
}

// bare is a model's name without what vendors spell differently: zai-org/GLM-5.3 and
// glm-5-3 are one model.
func bare(id string) string {
	id = strings.ToLower(id[strings.LastIndex(id, "/")+1:])

	return strings.NewReplacer(".", "-", ":", "-", "_", "-").Replace(id)
}

// fill lays an entry under what is known already. A process takes the levels its CLI names,
// not those of the API.
func (m *Listed) fill(e *entry, isHTTP bool) {
	m.Name = cmp.Or(m.Name, e.Name)
	m.Kind = cmp.Or(m.Kind, kindOf(m.ID, e.Type))
	m.Context = cmp.Or(m.Context, e.Limit.Context)
	m.MaxOutput = cmp.Or(m.MaxOutput, e.Limit.Output)
	m.Tools = e.Tools
	m.Input, m.Output = media(e.Modalities.Input), media(e.Modalities.Output)

	if len(m.Efforts) == 0 && isHTTP {
		m.Efforts = e.levels()
	}

	m.Reasoning = e.Reasoning || len(m.Efforts) > 0
}

// levels are the efforts an entry names, and none where its thinking can be turned off.
func (e *entry) levels() []string {
	named := map[string]bool{}
	for _, o := range e.Options {
		for _, v := range o.Values {
			named[v] = true
		}
	}

	if len(named) == 0 {
		return nil
	}

	for _, o := range e.Options {
		named["none"] = named["none"] || o.Type == "toggle"
	}

	var levels []string
	for _, level := range effort.Levels {
		if named[level] {
			levels = append(levels, level)
		}
	}

	return levels
}

// media are the catalogue's kinds by the names they have here.
func media(kinds []string) []string {
	var named []string
	for _, kind := range kinds {
		if kind == "pdf" {
			kind = "file"
		}

		named = append(named, kind)
	}

	return named
}
