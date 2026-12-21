package effort

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/shallow"
)

// Target is the upstream a body is written for.
type Target struct {
	Format     string // the spelling it takes; "" for the client's own, or the dialect's
	Dialect    string // chat | responses | messages
	Translated bool   // the body was rendered anew, not passed on as the client wrote it
	MaxOutput  int    // the model's output cap, 0 when unknown
	Mute       bool   // thinking has to stay off for this request
}

// formats are the spellings a dialect has, its default first.
var formats = map[string][]string{
	"chat":      {"effort", "reasoning", "toggle", "qwen", "template", "off"},
	"responses": {"effort", "reasoning", "off"},
	"messages":  {"budget", "adaptive", "off"},
}

// Apply settles what a request asks of a model and writes it into the outgoing body.
func Apply(o *shallow.Object, in Intent, efforts map[string]string, t Target) {
	ch := in.For(efforts)
	if ch == (Choice{}) || formats[t.Dialect] == nil {
		return
	}

	if t.Dialect == "responses" && t.Format == "reasoning" {
		t.Format = "effort" // the one spelling Responses has, by its other name
	}

	// On the pipe a client's own spelling stays as it wrote it, the level apart, where the
	// dialect has that spelling at all; spellings beside it that the dialect lacks go. A
	// switch turned off stays only on a model that can stop thinking.
	own := in.format(t.Dialect)
	isOwn := own != "" && slices.Contains(formats[t.Dialect], own)
	isBudgeted := t.Format == "adaptive" && budgeted(o.Get("thinking"))
	isStuck := in.Level == "none" && ch.On && in.Field != "input" // which names a level

	if !t.Translated && !t.Mute && isOwn && !isStuck && !isBudgeted &&
		(t.Format == "" || t.Format == own) {
		in.replace(o, ch, efforts)
		unspell(o, t.Dialect)

		return
	}

	// A format the dialect does not have gives way to the one it does.
	format := t.Format
	if !slices.Contains(formats[t.Dialect], format) {
		format = formats[t.Dialect][0]
	}

	// Only a model that lists its levels is known to take one beside an on-off switch.
	_, listed := efforts[ch.Level]

	strip(o)
	write(o, format, ch, t, listed, in.Field == "thinking.budget_tokens")
}

// budgeted reports thinking given a budget, which a model that takes only adaptive refuses
// even with an effort beside it.
func budgeted(thinking jsontext.Value) bool {
	var is struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(thinking, &is)

	return is.Type == "enabled"
}

// format is the spelling a client used, by the field that carried it.
func (in Intent) format(dialect string) string {
	switch in.Field {
	case "reasoning_effort":
		if dialect == "responses" {
			return "" // the Responses API has no such field: it takes reasoning.effort
		}

		return "effort"

	case "reasoning.enabled", "reasoning.max_tokens":
		if dialect == "responses" {
			return "" // the Responses API has no switch and no budget: it takes reasoning.effort
		}

		return "reasoning"

	case "reasoning.effort", "input":
		if dialect == "responses" {
			return "effort"
		}

		return "reasoning"

	case "output_config.effort":
		return "adaptive"

	case "thinking.budget_tokens":
		return "budget"

	case "thinking.type":
		if dialect == "messages" {
			return "adaptive"
		}

		return "toggle"

	case "thinking_budget", "enable_thinking":
		return "qwen"

	case "chat_template_kwargs.enable_thinking":
		return "template"
	}

	return ""
}

// replace changes the level inside the client's own spelling, where the model takes
// another than the one asked for.
func (in Intent) replace(o *shallow.Object, ch Choice, efforts map[string]string) {
	switch in.Field {
	case "output_config.effort", "reasoning_effort", "reasoning.effort":
		if ch.Literal != in.Wrote && ch.Literal != "" {
			set(o, in.Field, ch.Literal)
		}

	case "reasoning.max_tokens", "thinking.budget_tokens", "thinking_budget":
		// The budget is spent out of max_tokens, and has to stay under it.
		budget := ch.Budget

		var limit int
		if json.Unmarshal(o.Get("max_tokens"), &limit) == nil && limit > 0 {
			budget = min(budget, limit-1)
		}

		// Anthropic's least budget is 1024: a cap with no room for it leaves thinking off.
		if in.Field == "thinking.budget_tokens" && budget < 1024 {
			o.Delete("thinking")
			return
		}

		if budget != in.Budget && budget > 0 {
			set(o, in.Field, budget)
		}

	case "input":
		// A body rendered anew has lost its updates: the last one's level goes on top.
		if lastUpdate(o.Get("input")) == "" {
			set(o, "reasoning.effort", ch.Literal)
			return
		}

		o.Set("input", updated(o.Get("input"), efforts, ch.Literal))

		// What the conversation began at is still at the top, and has to be a level too.
		refit(o, "reasoning", efforts)

	case "thinking.type":
		// An effort beside thinking turned off still says how much to write.
		refit(o, "output_config", efforts)
	}
}

// refit puts the effort inside a field of the body at a level the model takes.
func refit(o *shallow.Object, field string, efforts map[string]string) {
	inner, err := shallow.Parse(o.Get(field))
	if err != nil || level(inner.Text("effort")) == "" {
		return
	}

	wrote := inner.Text("effort")
	if _, literal := Pick(efforts, level(wrote)); literal != wrote {
		set(o, field+".effort", literal)
	}
}

// updated is the input with its configuration updates at levels the model takes: the last,
// which is the request's own, at literal, and those before it each at its own.
func updated(input jsontext.Value, efforts map[string]string, literal string) jsontext.Value {
	var items []jsontext.Value
	if json.Unmarshal(input, &items) != nil {
		return input
	}

	changed := false

	for i, item := range slices.Backward(items) {
		it, err := shallow.Parse(item)
		if err != nil || it.Text("type") != "configuration_update" {
			continue
		}

		reasoning, err := shallow.Parse(it.Get("reasoning"))
		if err != nil || level(reasoning.Text("effort")) == "" {
			continue
		}

		wrote := reasoning.Text("effort")
		if literal == "" {
			_, literal = Pick(efforts, level(wrote))
		}

		if literal != wrote {
			set(it, "reasoning.effort", literal)
			items[i], changed = it.Bytes(), true
		}

		literal = ""
	}

	if !changed {
		return input
	}

	out, _ := json.Marshal(items)

	return out
}

// set writes one field of the body, by its dotted path, leaving its neighbours alone.
func set(o *shallow.Object, field string, v any) {
	patch, _ := json.Marshal(v)

	parts := strings.Split(field, ".")
	for _, part := range slices.Backward(parts) {
		patch = fmt.Appendf(nil, `{%q:%s}`, part, patch)
	}

	o.Merge(patch)
}

// alien are the spellings of thinking a dialect has no place for.
var alien = map[string][]string{
	"chat": {"output_config.effort"},
	"responses": {
		"reasoning_effort", "thinking", "enable_thinking", "thinking_budget",
		"reasoning.enabled", "reasoning.max_tokens", "output_config.effort",
		"chat_template_kwargs.enable_thinking",
	},
	"messages": {
		"reasoning_effort", "reasoning", "enable_thinking", "thinking_budget",
		"chat_template_kwargs.enable_thinking",
	},
}

// unspell removes the spellings of thinking a dialect has no place for.
func unspell(o *shallow.Object, dialect string) {
	for _, field := range alien[dialect] {
		if key, inner, ok := strings.Cut(field, "."); ok {
			without(o, key, inner)
		} else {
			o.Delete(field)
		}
	}
}

// strip removes every spelling of thinking from a body, and nothing beside them.
func strip(o *shallow.Object) {
	for _, key := range []string{
		"reasoning_effort", "thinking", "enable_thinking", "thinking_budget",
	} {
		o.Delete(key)
	}

	without(o, "reasoning", "effort", "max_tokens", "enabled")
	without(o, "output_config", "effort")
	without(o, "chat_template_kwargs", "enable_thinking")

	if lastUpdate(o.Get("input")) != "" {
		o.Set("input", unupdated(o.Get("input")))
	}
}

// unupdated is the input without the changes of effort made along it.
func unupdated(input jsontext.Value) jsontext.Value {
	var items, kept []jsontext.Value
	_ = json.Unmarshal(input, &items)

	for _, item := range items {
		it, err := shallow.Parse(item)
		if err != nil || it.Text("type") != "configuration_update" {
			kept = append(kept, item)
			continue
		}

		without(it, "reasoning", "effort")

		if len(it.Keys()) > 1 {
			kept = append(kept, it.Bytes())
		}
	}

	out, _ := json.Marshal(kept)

	return out
}

// without removes fields of an object inside the body, and the object once it is empty.
func without(o *shallow.Object, key string, fields ...string) {
	inner, err := shallow.Parse(o.Get(key))
	if err != nil {
		return
	}

	for _, f := range fields {
		inner.Delete(f)
	}

	if len(inner.Keys()) == 0 {
		o.Delete(key)
		return
	}

	o.Set(key, inner.Bytes())
}

// write spells a choice out. listed says the model names the level among its own; counted,
// that the client's output cap already has room for the budget it asked for.
func write(o *shallow.Object, format string, ch Choice, t Target, listed, counted bool) {
	off := ch.Level == "none"

	switch format {
	case "effort", "reasoning":
		if t.Dialect == "chat" && format == "effort" {
			if ch.Literal != "" {
				o.SetValue("reasoning_effort", ch.Literal)
			}

			return
		}

		if ch.Literal != "" {
			set(o, "reasoning.effort", ch.Literal)
		}

		// A request written anew has to ask for what a client replays on its next turn.
		if t.Dialect == "responses" && t.Translated && !off {
			set(o, "reasoning.summary", "auto")

			if !o.Has("include") {
				o.SetValue("include", []string{"reasoning.encrypted_content"})
			}
		}

	case "adaptive", "budget":
		writeMessages(o, format, ch, t, counted)

	case "toggle":
		if off {
			set(o, "thinking.type", "disabled")
			return
		}

		set(o, "thinking.type", "enabled")

		if listed && ch.Literal != "" {
			o.SetValue("reasoning_effort", ch.Literal)
		}

	case "qwen":
		o.SetValue("enable_thinking", !off)

		if !off && ch.Budget > 0 {
			o.SetValue("thinking_budget", ch.Budget)
		}

	case "template":
		set(o, "chat_template_kwargs.enable_thinking", !off)
	}
}

// writeMessages spells thinking the way Anthropic takes it, with what Anthropic refuses
// beside it taken out.
func writeMessages(o *shallow.Object, format string, ch Choice, t Target, counted bool) {
	if ch.Level == "none" {
		set(o, "thinking.type", "disabled")
		return
	}

	// Thinking and a forced tool do not go together, and the tool is what was asked for.
	var choice struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(o.Get("tool_choice"), &choice)

	if choice.Type == "any" || choice.Type == "tool" || t.Mute {
		return
	}

	for _, sampling := range []string{"temperature", "top_p", "top_k"} {
		o.Delete(sampling)
	}

	if format == "adaptive" {
		o.Set("thinking", []byte(`{"type":"adaptive","display":"summarized"}`))

		if ch.Literal != "" {
			set(o, "output_config.effort", ch.Literal)
		}

		return
	}

	// The budget comes out of max_tokens, so the cap grows by it, as far as the model goes;
	// then the budget has to stay under the cap, and above Anthropic's least.
	budget := cmp.Or(ch.Budget, budgets["medium"])

	var limit int
	_ = json.Unmarshal(o.Get("max_tokens"), &limit)

	if !counted {
		limit += budget
	}

	if t.MaxOutput > 0 {
		limit = min(limit, t.MaxOutput)
	}

	// A cap with no room for Anthropic's least budget leaves thinking off.
	if limit <= 1024 {
		return
	}

	budget = max(1024, min(budget, limit-1))

	o.SetValue("max_tokens", limit)
	o.Set("thinking", fmt.Appendf(nil, `{"type":"enabled","budget_tokens":%d}`, budget))
}
