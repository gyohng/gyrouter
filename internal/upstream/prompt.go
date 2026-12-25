package upstream

import (
	"cmp"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/dialect"
)

// flat is a request the way an agent takes one. An agent keeps its own conversation, so a
// conversation that arrives whole is told to it as text: the turns so far in tagged
// blocks, which from one request to the next only grow at the end.
type flat struct {
	system string
	prompt string

	images []*dialect.Media // of the whole conversation, as each request starts afresh
	recent int              // where the last turn's begin
}

const (
	callOpen, callClose = "<tool_call>", "</tool_call>"

	transcript = "The conversation so far follows, one tagged block per turn. " +
		"Write the assistant's next turn and nothing else."

	alone = "Answer from this conversation alone: run no commands, open no files, search nothing."

	toolless  = "You have no tools of your own here. "
	toolsHead = "To call one of the caller's tools below, write\n\n" +
		callOpen + `{"name": "…", "arguments": {…}}` + callClose + "\n\n" +
		"and end your turn: the result comes back in the next one."
)

// flatten tells a request as text. A process with no place for a system prompt gets it
// first in the prompt, and is told to answer alone, unless it has tools of its own to use.
func flatten(r *dialect.Request, ownTools, ownSystem bool) flat {
	var system []string
	if !ownSystem && !ownTools {
		system = []string{alone}
	}

	for _, b := range r.System {
		system = append(system, b.Text)
	}

	if tools := toolsText(r); tools != "" {
		if !ownTools {
			tools = toolless + tools
		}

		system = append(system, tools)
	}

	last := len(r.Messages) - 1
	f := flat{}

	start := turnStart(r)
	for i := range r.Messages {
		if i == start {
			f.recent = len(f.images)
		}

		for _, b := range blocksOf(r.Messages[i : i+1]) {
			if b.Kind == "image" {
				f.images = append(f.images, b.Media)
			}
		}
	}

	if last == 0 && ownSystem && plain(r.Messages[0]) {
		f.system, f.prompt = strings.Join(system, "\n\n"), said(r, r.Messages[0])
		return f
	}

	f.system = strings.Join(append(system, transcript), "\n\n")

	var turns []string
	if !ownSystem {
		turns, f.system = []string{tagged("system", f.system)}, ""
	}

	for _, m := range r.Messages {
		turns = append(turns, tagged(m.Role, said(r, m)))
	}

	f.prompt = strings.Join(turns, "\n\n")

	return f
}

// shown is the images a process that takes them is given: all it can open, as links if it
// takes links. An earlier one it cannot open stays only mentioned; one of the last turn is
// what it is asked about, so the process is unfit for it.
func (f *flat) shown(name string, takes, links bool) ([]*dialect.Media, error) {
	var images []*dialect.Media

	for i, m := range f.images {
		switch {
		case takes && (m.Data != "" || links && m.URL != ""):
			images = append(images, m)
		case i < f.recent:
		case !takes:
			return nil, Unfit(name + " takes no images")
		default:
			return nil, Unfit(name + " takes an image as data, not as a link")
		}
	}

	return images, nil
}

// lastTurn is the last turn's blocks: every message since the last answer, and what
// their tool results hold, as a screenshot a tool returned is as much to be seen as one the
// user attached.
func lastTurn(r *dialect.Request) []dialect.Block {
	return blocksOf(r.Messages[turnStart(r):])
}

// turnStart is the index of the last turn's first message.
func turnStart(r *dialect.Request) int {
	answer := func(i int) bool { return r.Messages[i].Role == "assistant" }

	first := len(r.Messages) - 1
	for first > 0 && !answer(first) && !answer(first-1) {
		first--
	}

	return first
}

func blocksOf(messages []dialect.Message) []dialect.Block {
	var blocks []dialect.Block
	for _, m := range messages {
		for _, b := range m.Blocks {
			blocks = append(blocks, b)
			if b.Kind == "result" {
				blocks = append(blocks, b.Result.Blocks...)
			}
		}
	}

	return blocks
}

// unheard is the first kind of media in the last turn that a process is only told of, never
// given: answering it would be answering blind. Earlier turns are history, and their media
// are mentioned.
func unheard(r *dialect.Request) string {
	for _, b := range lastTurn(r) {
		switch {
		case b.Kind == "audio" || b.Kind == "video":
			return b.Kind
		case b.Kind == "file":
			if _, ok := b.Media.Words(); !ok {
				return b.Kind
			}
		case b.Kind == "image" && b.Media.FileID != "":
			return "image by its file_id"
		}
	}

	return ""
}

func tagged(role, text string) string {
	return fmt.Sprintf("<%s>\n%s\n</%[1]s>", role, text)
}

// plain reports whether a turn is only what a user typed and attached.
func plain(m dialect.Message) bool {
	for _, b := range m.Blocks {
		if b.Kind != "text" && b.Kind != "image" {
			return false
		}
	}

	return m.Role == "user"
}

// said is one turn as text: calls and their results in the notation the model is asked to
// write them in, thinking left out.
func said(r *dialect.Request, m dialect.Message) string {
	var parts []string

	for _, b := range m.Spoken() {
		switch b.Kind {
		case "text":
			parts = append(parts, b.Text)

		case "call":
			call, _ := json.Marshal(written{b.Call.Name, b.Call.Args})
			parts = append(parts, callOpen+string(call)+callClose)

		case "result":
			result := fmt.Sprintf("<tool_result name=%q>\n%s\n</tool_result>",
				called(r, b.Result.ID), said(r, dialect.Message{Blocks: b.Result.Said()}))
			parts = append(parts, result)

		case "file":
			s, ok := b.Media.Words()
			if !ok {
				parts = append(parts, "[file]")
				continue
			}

			parts = append(parts, fmt.Sprintf("<file name=%q>\n%s\n</file>", b.Media.Name, s))

		case "image", "audio", "video":
			parts = append(parts, "["+b.Kind+"]")
		}
	}

	return strings.Join(parts, "\n")
}

// called is the name of the tool a call with this id went to.
func called(r *dialect.Request, id string) string {
	for _, m := range r.Messages {
		for _, b := range m.Blocks {
			if b.Kind == "call" && b.Call.ID == id {
				return b.Call.Name
			}
		}
	}

	return ""
}

// written is a tool call as the model writes it.
type written struct {
	Name      string         `json:"name"`
	Arguments jsontext.Value `json:"arguments"`
}

// toolsText is what a model is told of the caller's tools, or nothing when there are none
// it may call.
func toolsText(r *dialect.Request) string {
	if len(r.Tools) == 0 || r.Choice.Mode == "none" {
		return ""
	}

	lines := []string{toolsHead}

	switch r.Choice.Mode {
	case "required":
		lines = append(lines, "You have to call a tool in this turn.")
	case "tool":
		lines = append(lines, fmt.Sprintf("You have to call %s in this turn.", r.Choice.Name))
	}

	lines = append(lines, "<tools>")

	for _, t := range r.Tools {
		tool, _ := json.Marshal(struct {
			Name        string         `json:"name"`
			Description string         `json:"description,omitzero"`
			Parameters  jsontext.Value `json:"parameters,omitzero"`
		}{t.Name, t.Description, t.Parameters()})

		lines = append(lines, string(tool))
	}

	return strings.Join(append(lines, "</tools>"), "\n")
}

// calls reads an answer's text for the calls of the caller's tools written into it. Text
// passes on as it comes; a call is held until it closes and passes on as a call.
type calls struct {
	tools []string // the names it may call
	held  string   // from where a call may have opened
	n     int      // calls so far
}

func callsIn(r *dialect.Request) calls {
	var c calls

	if r.Choice.Mode != "none" {
		for _, t := range r.Tools {
			c.tools = append(c.tools, t.Name)
		}
	}

	return c
}

// text takes the next piece of an answer.
func (c *calls) text(s string) []dialect.Event {
	var events []dialect.Event

	pass := func(text string) {
		if text != "" {
			events = append(events, dialect.Event{Kind: "text", Text: text})
		}
	}

	if len(c.tools) == 0 {
		pass(s)
		return events
	}

	rest := c.held + s
	c.held = ""

	for {
		open := strings.Index(rest, callOpen)
		if open < 0 {
			// The end of this piece may be the beginning of a tag.
			keep := len(rest) - overlap(rest, callOpen)
			pass(rest[:keep])
			c.held = rest[keep:]

			return events
		}

		pass(rest[:open])

		end := strings.Index(rest[open:], callClose)
		if end < 0 {
			c.held = rest[open:]
			return events
		}

		whole := rest[open : open+end+len(callClose)]
		rest = rest[open+end+len(callClose):]

		var w written
		body := strings.TrimSuffix(strings.TrimPrefix(whole, callOpen), callClose)

		if json.Unmarshal([]byte(body), &w) != nil || !slices.Contains(c.tools, w.Name) {
			pass(whole)
			continue
		}

		call := &dialect.Call{ID: "call_" + strings.ToLower(rand.Text()[:16]), Name: w.Name}
		events = append(events,
			dialect.Event{Kind: "call", Index: c.n, Call: call},
			dialect.Event{Kind: "args", Index: c.n, Text: cmp.Or(string(w.Arguments), "{}")})
		c.n++
	}
}

// end closes the answer: what was held and never became a call is text after all, and an
// answer that called a tool stopped for it.
func (c *calls) end(stop string) []dialect.Event {
	var events []dialect.Event
	if c.held != "" {
		events = append(events, dialect.Event{Kind: "text", Text: c.held})
	}

	if c.n > 0 {
		stop = "tool"
	}

	return append(events, dialect.Event{Kind: "stop", Stop: stop})
}

// overlap is how much of the end of s is the beginning of tag.
func overlap(s, tag string) int {
	for n := min(len(s), len(tag)-1); n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}

	return 0
}
