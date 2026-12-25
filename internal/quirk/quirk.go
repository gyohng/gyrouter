// Package quirk learns an upstream's habits from its own complaints. Most quirks announce
// themselves: the upstream answers 400 and says which parameter it will not take, and that
// is enough to ask it properly the next time.
package quirk

import (
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// Learned is what one target has taught about one dialect.
type Learned struct {
	Thinking    string   `json:"thinking,omitzero"`  // the spelling of effort it takes
	MaxTokens   string   `json:"maxTokens,omitzero"` // the name it takes the output cap under
	NoDeveloper bool     `json:"noDeveloper,omitzero"`
	SystemFirst bool     `json:"systemFirst,omitzero"` // takes a system message only at the start
	Signed      bool     `json:"signed,omitzero"`      // takes a tool call only with a proof
	OneSampler  bool     `json:"oneSampler,omitzero"`  // takes temperature or top_p, not both
	ShortCalls  bool     `json:"shortCalls,omitzero"`  // takes tool call ids of nine characters
	ByResponses bool     `json:"byResponses,omitzero"` // takes tools over Responses, not chat
	FreeTools   bool     `json:"freeTools,omitzero"`   // thinks only when no tool is forced
	Thoughts    bool     `json:"thoughts,omitzero"`    // wants thinking back with every reply
	Drop        []string `json:"drop,omitempty"`       // top-level parameters it will not take
	DropSaid    []string `json:"dropSaid,omitempty"`   // fields of a message it will not take
	Levels      []string `json:"levels,omitempty"`     // the effort levels it has
	MaxOutput   int      `json:"maxOutput,omitzero"`   // the most it will write

	// NoThinking strips thinking from the conversation. It is for the request in hand and
	// never kept: the next conversation's thinking may well be this account's own.
	NoThinking bool `json:"-"`
}

// kept are the parameters that decide what the client gets back. An upstream that will
// not take one of them cannot serve the request, and dropping it would only hide that.
var kept = []string{
	"model", "messages", "input", "system", "instructions", "tools", "tool_choice",
	"stream", "stop", "stop_sequences", "n", "response_format", "text",
	"previous_response_id", "conversation", "thread", "audio",
}

// Needs reports whether a request cannot do without a parameter: one that is kept, or
// modalities that ask for more than text.
func Needs(o *shallow.Object, name string) bool {
	if name == "modalities" {
		var kinds []string
		_ = json.Unmarshal(o.Get(name), &kinds)

		return slices.ContainsFunc(kinds, func(kind string) bool { return kind != "text" })
	}

	return slices.Contains(kept, name)
}

// keptSaid are the fields a message is made of.
var keptSaid = []string{"role", "content", "tool_calls", "tool_call_id", "audio"}

// Teach reads a complaint about a body that was sent: what l becomes with its lesson in
// it, the lesson in a few words, and whether there was one l did not hold already.
func (l Learned) Teach(complaint string, sent *shallow.Object) (Learned, string, bool) {
	said := strings.ToLower(complaint)

	for _, lesson := range lessons {
		next := l
		if what := lesson(&next, said, sent); what != "" {
			return next, what, true
		}
	}

	return l, "", false
}

// WantsResponses tells a complaint that a model takes tools over Responses alone.
func WantsResponses(complaint string) bool {
	return byResponses.MatchString(strings.ToLower(complaint))
}

// A lesson changes l if the complaint is the kind it knows and teaches something new, and
// names the change. They are tried in order, the particular before the general.
var lessons = []func(l *Learned, said string, sent *shallow.Object) string{
	func(l *Learned, said string, _ *shallow.Object) string {
		if !newName.MatchString(said) || l.MaxTokens == "max_completion_tokens" {
			return ""
		}

		l.MaxTokens = "max_completion_tokens"

		return "maxTokens: max_completion_tokens"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		m := tooMany.FindStringSubmatch(said)
		if m == nil || !strings.Contains(said, "max_") ||
			// what room this one conversation has left; Groq names the context_window in passing
			strings.Contains(strings.ReplaceAll(said, "context_window", ""), "context") {
			return ""
		}

		most, _ := strconv.Atoi(strings.Join(m[1:], ""))
		if most <= 0 || most == l.MaxOutput {
			return ""
		}

		l.MaxOutput = most

		return fmt.Sprintf("cap %d", most)
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !strings.Contains(said, "max_completion_tokens") || !refused.MatchString(said) ||
			l.MaxTokens != "" {
			return ""
		}

		l.MaxTokens = "max_tokens"

		return "maxTokens: max_tokens"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !wantsAdaptive.MatchString(said) || l.Thinking == "adaptive" {
			return ""
		}

		l.Thinking = "adaptive"

		return "thinking: adaptive"
	},

	// "Supported values are: 'low', 'medium', and 'high'."
	func(l *Learned, said string, _ *shallow.Object) string {
		m := values.FindStringSubmatch(said)
		if m == nil {
			return ""
		}

		var levels []string

		for _, word := range words.FindAllString(m[1], -1) {
			switch {
			case word == "and" || word == "or":
			case !slices.Contains(effort.Levels, word):
				return "" // a list of something else: roles, formats
			default:
				levels = append(levels, word)
			}
		}

		if len(levels) == 0 || slices.Equal(levels, l.Levels) {
			return ""
		}

		l.Levels = levels

		return "levels: " + strings.Join(levels, " ")
	},

	// "Unsupported reasoning_effort 'xhigh' for this model": no list, only the level refused,
	// which is struck from those it is taken to have so that the next try rounds past it.
	func(l *Learned, said string, _ *shallow.Object) string {
		m := struck.FindStringSubmatch(said)
		if m == nil || !slices.Contains(effort.Levels, m[1]) {
			return ""
		}

		levels := l.Levels
		if len(levels) == 0 {
			levels = effort.Levels
		}

		if !slices.Contains(levels, m[1]) || len(levels) == 1 {
			return ""
		}

		l.Levels = slices.DeleteFunc(slices.Clone(levels), func(s string) bool { return s == m[1] })

		return "levels: " + strings.Join(l.Levels, " ")
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !wantsBudget.MatchString(said) || l.Thinking != "" && l.Thinking != "adaptive" {
			return ""
		}

		l.Thinking = "budget"

		return "thinking: budget"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !strings.Contains(said, "developer") || !refused.MatchString(said) || l.NoDeveloper {
			return ""
		}

		l.NoDeveloper = true

		return "noDeveloper"
	},

	// The chat templates of Qwen say so.
	func(l *Learned, said string, _ *shallow.Object) string {
		if !systemFirst.MatchString(said) || l.SystemFirst {
			return ""
		}

		l.SystemFirst = true

		return "later system messages as the user's"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !oneSampler.MatchString(said) || l.OneSampler {
			return ""
		}

		l.OneSampler = true

		return "drops top_p beside temperature"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !freeTools.MatchString(said) || l.FreeTools {
			return ""
		}

		l.FreeTools = true

		return "freeTools: a forced tool goes without thinking"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !thoughts.MatchString(said) || l.Thoughts {
			return ""
		}

		l.Thoughts = true

		return "thoughts: every reply goes back with its thinking"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !longID.MatchString(said) || l.ShortCalls {
			return ""
		}

		l.ShortCalls = true

		return "shortCalls: tool call ids of nine characters"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !noSignature.MatchString(said) || l.Signed {
			return ""
		}

		l.Signed = true

		return "signed: other models' tool calls get a stand-in signature"
	},

	func(l *Learned, said string, _ *shallow.Object) string {
		if !badSignature.MatchString(said) || l.NoThinking {
			return ""
		}

		l.NoThinking = true

		return "thinking stripped: its signature belongs to another account"
	},

	// "messages.1.assistant.reasoning_content: property … is unsupported": another model's
	// field, sent back by a client that keeps the whole message.
	func(l *Learned, said string, sent *shallow.Object) string {
		if !refused.MatchString(said) {
			return ""
		}

		for _, pattern := range ofMessage {
			m := pattern.FindStringSubmatch(said)
			if m == nil || slices.Contains(keptSaid, m[1]) || slices.Contains(l.DropSaid, m[1]) ||
				!strings.Contains(string(sent.Get("messages")), `"`+m[1]+`"`) {
				continue
			}

			l.DropSaid = append(slices.Clip(l.DropSaid), m[1])

			return "drops " + m[1] + " of messages"
		}

		return ""
	},

	func(l *Learned, said string, sent *shallow.Object) string {
		for _, pattern := range unknown {
			m := pattern.FindStringSubmatch(said)
			if m == nil {
				continue
			}

			// Only ever from the top level — tools.0.strict names tools — and only what
			// was sent: a quoted word may as well be a model or a value.
			name, _, _ := strings.Cut(strings.NewReplacer("[", ".", "/", ".").Replace(m[1]), ".")
			if !sent.Has(name) || Needs(sent, name) || slices.Contains(l.Drop, name) {
				continue
			}

			l.Drop = append(slices.Clip(l.Drop), name)

			return "drops " + name
		}

		return ""
	},
}

const param = `["'` + "`" + `]?([a-z_][a-z0-9_.\[\]/]*)["'` + "`" + `]?`

var (
	refused = regexp.MustCompile(`unknown|unrecognized|unsupported|not supported|not permitted|` +
		`not allowed|unexpected|invalid|not one of|does not match|should be`)

	newName       = regexp.MustCompile(`max_tokens\W+is not supported.*max_completion_tokens`)
	wantsAdaptive = regexp.MustCompile(
		`thinking\.type\.enabled\W+is not supported|use\W+thinking\.type\.adaptive`)
	wantsBudget = regexp.MustCompile(
		`(adaptive|output_config)\W.*(unknown|unrecognized|not supported|not permitted|` +
			`unexpected|does not match)|should be 'enabled' or 'disabled'`)
	systemFirst = regexp.MustCompile(`system message must be (at the beginning|first)`)
	oneSampler  = regexp.MustCompile(`temperature\W+and\W+top_p\W+cannot both be`)
	byResponses = regexp.MustCompile(`function tools.*/v1/responses`)
	freeTools   = regexp.MustCompile(`tool_choice.*thinking|thinking.*tool_choice`)
	thoughts    = regexp.MustCompile(`reasoning_content.*(must be passed back|is missing)`)
	longID      = regexp.MustCompile(
		`tool call id was .* with a length of 9|tool_call(_id|s\W+\d+\W+id)\W+string too long`)
	noSignature  = regexp.MustCompile(`missing an? \W*thought_?signature`)
	badSignature = regexp.MustCompile(
		`signature.*(invalid|not valid|does not match|could not be verified)|invalid\W+signature|` +
			`encrypted.content.*could not be|could not decrypt.*encrypted.content`)

	// The list ends with its sentence.
	values = regexp.MustCompile(
		`(?:supported values are|input should be|must be|expected one of)\W*([^.]*)`)
	struck = regexp.MustCompile(
		`(?:unsupported|invalid|not support(?:ed)?)\W+` +
			`(?:reasoning_effort|effort|reasoning)\W+(?:value\W+)?([a-z]+)`)
	words = regexp.MustCompile(`[a-z_]+`)

	// "max_tokens: 100000 > 64000, which is the maximum allowed number of output tokens"
	tooMany = regexp.MustCompile(`tokens\W+\d+ > (\d+)|at most (\d+)|` +
		"less than or equal to [\"'`]?(\\d+)|" +
		`range of max_\w+ (?:is|should be) \[\d+, ?(\d+)\]|expected a value <= (\d+)|` +
		`maximum (?:allowed )?(?:value )?(?:is|of) (\d+)`)

	ofMessage = []*regexp.Regexp{
		regexp.MustCompile(`messages\W+\d+\W+(?:(?:assistant|user|system|tool)\W+)?([a-z_]+)`),
		regexp.MustCompile(`messages\W+\d+\W+property\W+([a-z_]+)`),
	}

	unknown = []*regexp.Regexp{
		regexp.MustCompile(`(?:unknown|unsupported|unrecognized|unexpected) ` +
			`(?:parameter|field|argument|name|key)s?:? ` + param),
		regexp.MustCompile(`unrecognized request arguments? supplied:? ` + param),
		regexp.MustCompile(`unexpected keyword argument ` + param),
		regexp.MustCompile(param + `:? extra inputs are not permitted`),
		regexp.MustCompile(`additional properties are not allowed \(` + param + ` was unexpected`),

		// "'temperature' does not support 0.2 with this model"
		regexp.MustCompile(param +
			` (?:is not supported|is unsupported|does not support|is not allowed|is deprecated|` +
			`is not permitted)`),
	}
)
