// Package effort is about how hard a model is asked to think. Clients ask in a dozen
// spellings, upstreams take a dozen others, and every model has its own few levels: a
// request is read in any spelling, settled on a level the model has, and written in the
// one spelling its upstream takes.
package effort

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/shallow"
)

// Levels are the reasoning efforts, lowest first.
var Levels = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

var loose = map[string]string{
	"off": "none", "min": "minimal", "med": "medium", "extra_high": "xhigh",
	"maximum": "max", "ultra": "max",
}

// budgets is the thinking tokens that stand for a level where an upstream counts them.
var budgets = map[string]int{
	"minimal": 1024, "low": 4096, "medium": 8192, "high": 16384, "xhigh": 32768, "max": 65536,
}

// level reads the name of a level loosely; "" when it names none.
func level(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = cmp.Or(loose[name], name)

	if !slices.Contains(Levels, name) {
		return ""
	}

	return name
}

// Named splits a model name that carries a level, as in glm-5(high), for the clients that
// have nowhere else to say one. level is "" when the name carries none.
func Named(model string) (string, string) {
	base, inner, opened := strings.Cut(model, "(")
	inner, closed := strings.CutSuffix(inner, ")")

	if lvl := level(inner); opened && closed && lvl != "" {
		return base, lvl
	}

	return model, ""
}

// nearest is the level whose budget is closest to n on a log scale.
func nearest(n int) string {
	best, gap := "minimal", math.Inf(1)

	for _, l := range Levels[1:] {
		if d := math.Abs(math.Log(float64(n) / float64(budgets[l]))); d < gap {
			best, gap = l, d
		}
	}

	return best
}

// Intent is what a client asked for.
type Intent struct {
	Level  string // one of Levels; "" when it named none
	Budget int    // thinking tokens, when it counted them
	On     bool   // it asked for thinking without saying how much

	Field string // the field that said so, as the client spelled it; "" when nothing did
	Wrote string // the level in the client's own word
}

// Read finds what a body asks for, whichever spelling it uses. Off is taken at its word
// even beside a level: Claude Code sends an effort with thinking disabled.
func Read(o *shallow.Object) Intent {
	var (
		output struct {
			Effort string `json:"effort"`
		}
		reasoning struct {
			Effort    string `json:"effort"`
			MaxTokens int    `json:"max_tokens"`
			Enabled   *bool  `json:"enabled"`
		}
		thinking struct {
			Type   string `json:"type"`
			Budget int    `json:"budget_tokens"`
		}
		template struct {
			Enabled *bool `json:"enable_thinking"`
		}
		enabled *bool
		budget  int
		effort  string
	)

	// A field that is not there must leave its variable alone: decoding nothing into a
	// pointer still allocates it.
	for key, v := range map[string]any{
		"output_config": &output, "reasoning": &reasoning, "thinking": &thinking,
		"chat_template_kwargs": &template, "enable_thinking": &enabled,
		"thinking_budget": &budget, "reasoning_effort": &effort,
	} {
		if o.Has(key) {
			_ = json.Unmarshal(o.Get(key), v)
		}
	}

	off := func(b *bool) bool { return b != nil && !*b }
	named := func(field, wrote string) Intent {
		return Intent{Level: level(wrote), Field: field, Wrote: wrote}
	}
	counted := func(field string, n int) Intent {
		return Intent{Level: nearest(n), Budget: n, Field: field}
	}

	switch {
	case thinking.Type == "disabled":
		return Intent{Level: "none", Field: "thinking.type"}
	case off(reasoning.Enabled):
		return Intent{Level: "none", Field: "reasoning.enabled"}
	case off(enabled):
		return Intent{Level: "none", Field: "enable_thinking"}
	case off(template.Enabled):
		return Intent{Level: "none", Field: "chat_template_kwargs.enable_thinking"}

	case level(output.Effort) != "":
		return named("output_config.effort", output.Effort)
	case level(effort) != "":
		return named("reasoning_effort", effort)
	}

	// A client that changes its mind mid-conversation says so in the input and leaves the
	// top-level effort as it was, to keep the cached prefix.
	if changed := lastUpdate(o.Get("input")); changed != "" {
		return named("input", changed)
	}

	switch {
	case level(reasoning.Effort) != "":
		return named("reasoning.effort", reasoning.Effort)
	case reasoning.MaxTokens > 0:
		return counted("reasoning.max_tokens", reasoning.MaxTokens)
	case thinking.Budget > 0:
		return counted("thinking.budget_tokens", thinking.Budget)
	case thinking.Type == "adaptive" || thinking.Type == "enabled":
		return Intent{On: true, Field: "thinking.type"}
	case reasoning.Enabled != nil:
		return Intent{On: true, Field: "reasoning.enabled"}
	case budget > 0:
		return counted("thinking_budget", budget)
	case enabled != nil:
		return Intent{On: true, Field: "enable_thinking"}
	case template.Enabled != nil:
		return Intent{On: true, Field: "chat_template_kwargs.enable_thinking"}
	}

	return Intent{}
}

// Changed is the intent once a later message of Anthropic's names another level. With
// thinking off there is none to change.
func (in Intent) Changed(to string) Intent {
	if level(to) == "" || in.Level == "none" {
		return in
	}

	return Intent{Level: level(to), Field: "output_config.effort", Wrote: to}
}

// lastUpdate is the level of the last configuration_update item in a Responses input.
func lastUpdate(input jsontext.Value) string {
	if input.Kind() != '[' || !bytes.Contains(input, []byte("configuration_update")) {
		return ""
	}

	var items []struct {
		Type      string `json:"type"`
		Reasoning struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
	}
	_ = json.Unmarshal(input, &items)

	for _, it := range slices.Backward(items) {
		if it.Type == "configuration_update" && level(it.Reasoning.Effort) != "" {
			return it.Reasoning.Effort
		}
	}

	return ""
}

// Pick settles a level on a model that takes only some: the level taken, and the word
// that stands for it upstream. efforts lists the model's levels; without a list every
// level passes as it is.
func Pick(efforts map[string]string, want string) (taken, literal string) {
	if literal, ok := efforts[want]; ok {
		return want, literal
	}

	var listed []string
	for _, l := range Levels[1:] {
		if _, ok := efforts[l]; ok {
			listed = append(listed, l)
		}
	}

	if len(listed) == 0 {
		return want, want
	}

	// A model that cannot stop thinking thinks as little as it can.
	if want == "none" {
		return listed[0], efforts[listed[0]]
	}

	at := slices.Index(Levels, want)
	above, below := "", ""

	for _, l := range listed {
		switch i := slices.Index(Levels, l); {
		case i < at:
			below = l
		case above == "":
			above = l
		}
	}

	// Up to the next level the model has — but not onto its top one while there is a
	// lower: the top is the expensive one, and has to be asked for by name.
	taken = above
	if above == "" || above == listed[len(listed)-1] && below != "" {
		taken = below
	}

	return taken, efforts[taken]
}

// Choice is what goes upstream.
type Choice struct {
	Level   string // the level taken; "" when none is named
	Literal string // the word that stands for it upstream
	Budget  int    // thinking tokens, for a format that counts them
	On      bool   // thinking is wanted
}

// For settles what a model is asked, given what the client asked. The zero Choice says
// nothing at all, and the upstream's own default applies. Thinking asked for without a
// level is asked for at medium, which an upstream that takes only levels can be told.
func (in Intent) For(efforts map[string]string) Choice {
	want := cmp.Or(in.Level, level(efforts["default"]))
	if want == "" && !in.On {
		return Choice{}
	}

	if want == "" {
		want = "medium"
	}

	ch := Choice{}
	ch.Level, ch.Literal = Pick(efforts, want)
	ch.On = ch.Level != "none"
	ch.Budget = budgets[ch.Level]

	// The client's own count stands unless the level moved.
	if in.Budget > 0 && ch.Level == in.Level {
		ch.Budget = in.Budget
	}

	return ch
}
