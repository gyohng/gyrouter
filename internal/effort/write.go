package effort

import (
	"bytes"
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
	Google     bool   // it is Gemini, which has a spelling of its own beside the format
}

// formats are the spellings a dialect has, its default first.
var formats = map[string][]string{
	"chat":      {"effort", "reasoning", "toggle", "string", "qwen", "template", "off"},
	"responses": {"effort", "reasoning", "off"},
	"messages":  {"budget", "adaptive", "off"},
}

// Apply settles what a request asks of a model and writes it into the outgoing body.
func Apply(o *shallow.Object, in Intent, efforts map[string]string, t Target) {
	ch := in.For(efforts)
	if formats[t.Dialect] == nil {
		return
	}

	isGoogle := t.Google && t.Format != "off"
	if !isGoogle {
		withoutGoogle(o)
	}

	if ch == (Choice{}) && t.Format != "off" {
		return
	}

	// A thinking_config that names no level asks for the thoughts, or for as much as Gemini
	// likes, and the model's default beside it would be refused.
	if isGoogle && in.Field == "" && bytes.Contains(o.Get("extra_body"), []byte("thinking_config")) {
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
	isRenamed := t.Format == "template" && in.Field == "chat_template_args.enable_thinking"
	isStuck := in.Level == "none" && ch.On && in.changing() == nil // which names a level

	isTaken := isOwn && !isBudgeted && !isRenamed && (t.Format == "" || t.Format == own)

	// Gemini shows its thoughts only beside its own spelling, but not every model of it takes
	// a budget of 0.
	if isGoogle && in.Level != "none" {
		isTaken = isTaken || in.Field == googleLevel || in.Field == googleBudget
	}

	if !t.Translated && !t.Mute && !isStuck && isTaken {
		in.replace(o, ch, efforts)
		in.settle(o, ch, efforts, t.Dialect)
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

	strip(o, format, t.Dialect)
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

	case "output_config.effort", "messages":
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

	case "thinking":
		return "string"

	// vLLM and llama.cpp take a budget of their own beside what the template takes; Baseten has
	// its own name for the template's.
	case "chat_template_kwargs.enable_thinking", "chat_template_kwargs.thinking",
		"chat_template_kwargs.reasoning_effort", "chat_template_args.enable_thinking",
		"thinking_token_budget", "thinking_budget_tokens", "reasoning_budget_tokens":
		return "template"
	}

	return ""
}

// replace changes the level inside the client's own spelling, where the model takes
// another than the one asked for.
func (in Intent) replace(o *shallow.Object, ch Choice, efforts map[string]string) {
	switch in.Field {
	case "output_config.effort", "reasoning_effort", "reasoning.effort", "thinking",
		"chat_template_kwargs.reasoning_effort", googleLevel:
		if ch.Literal != in.Wrote && ch.Literal != "" {
			set(o, in.Field, ch.Literal)
		}

	case "reasoning.max_tokens", "thinking.budget_tokens", "thinking_budget",
		"thinking_token_budget", "thinking_budget_tokens", "reasoning_budget_tokens", googleBudget:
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

	case "input", "messages":
		c := in.changing()

		// A body rendered anew has lost its changes: the last one's level goes on top.
		if c.last(o) == "" {
			set(o, c.holder+".effort", ch.Literal)
			return
		}

		c.fit(o, efforts, ch.Literal)

		// What the conversation began at is still at the top, and has to be a level too.
		refit(o, c.holder, efforts)

	case "thinking.type":
		// An effort beside thinking turned off still says how much to write.
		refit(o, "output_config", efforts)

		for _, c := range changes {
			c.fit(o, efforts, "")
		}
	}
}

// settle names the model's default level beside thinking switched on without one. A switch
// with no place for a level keeps to itself.
func (in Intent) settle(o *shallow.Object, ch Choice, efforts map[string]string, dialect string) {
	usual := level(efforts["default"])
	if !in.On || usual == "" || usual == "none" {
		return
	}

	_, listed := efforts[ch.Level]

	switch {
	case in.Field == "reasoning.enabled":
		set(o, "reasoning.effort", ch.Literal)
	case in.Field == "thinking.type" && dialect == "messages":
		set(o, "output_config.effort", ch.Literal)
	case in.Field == "thinking.type" && listed:
		set(o, "reasoning_effort", ch.Literal)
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
		"thinking_token_budget", "thinking_budget_tokens", "reasoning_budget_tokens",
		"reasoning.enabled", "reasoning.max_tokens", "output_config.effort",
		"chat_template_kwargs.enable_thinking", "chat_template_kwargs.thinking",
		"chat_template_kwargs.reasoning_effort", "chat_template_args.enable_thinking",
	},
	"messages": {
		"reasoning_effort", "reasoning", "enable_thinking", "thinking_budget",
		"thinking_token_budget", "thinking_budget_tokens", "reasoning_budget_tokens",
		"chat_template_kwargs.enable_thinking", "chat_template_kwargs.thinking",
		"chat_template_kwargs.reasoning_effort", "chat_template_args.enable_thinking",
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

// strip removes every spelling of thinking from a body, and nothing beside them. The budgets
// of vLLM and llama.cpp stay for the format that is theirs, and what else a reasoning object
// holds, as its summary, for an upstream that is still sent one.
func strip(o *shallow.Object, format, dialect string) {
	for _, key := range []string{
		"reasoning_effort", "thinking", "enable_thinking", "thinking_budget",
	} {
		o.Delete(key)
	}

	if format != "template" {
		o.Delete("thinking_token_budget")
		o.Delete("thinking_budget_tokens")
		o.Delete("reasoning_budget_tokens")
	}

	if format == "reasoning" || dialect == "responses" && format == "effort" {
		without(o, "reasoning", "effort", "max_tokens", "enabled")
	} else {
		o.Delete("reasoning")
	}

	without(o, "output_config", "effort")
	without(o, "chat_template_kwargs", "enable_thinking", "thinking", "reasoning_effort")
	without(o, "chat_template_args", "enable_thinking")
	withoutGoogle(o)

	for _, c := range changes {
		c.drop(o)
	}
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

// withoutGoogle removes Gemini's thinking_config, which sits two deep.
func withoutGoogle(o *shallow.Object) {
	extra, err := shallow.Parse(o.Get("extra_body"))
	if err != nil || !extra.Has("google") {
		return
	}

	without(extra, "google", "thinking_config")
	o.Set("extra_body", extra.Bytes())

	if len(extra.Keys()) == 0 {
		o.Delete("extra_body")
	}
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

	case "string":
		if ch.Literal != "" {
			o.SetValue("thinking", ch.Literal)
		}

	case "qwen":
		o.SetValue("enable_thinking", !off)

		if !off && ch.Budget > 0 {
			o.SetValue("thinking_budget", ch.Budget)
		}

	case "template":
		set(o, "chat_template_kwargs.enable_thinking", !off)

		if !off && listed && ch.Literal != "" {
			o.SetValue("reasoning_effort", ch.Literal)
		}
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
