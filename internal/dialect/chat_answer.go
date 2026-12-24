package dialect

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
)

// chatChunk is an answer, whole or one piece of a stream.
type chatChunk struct {
	ID      string         `json:"id"`
	Object  string         `json:"object"`
	Created any            `json:"created"` // unread: some send it with a fraction
	Model   string         `json:"model"`
	Choices []chatChoice   `json:"choices"`
	Usage   *chatCounts    `json:"usage,omitzero"`
	Error   jsontext.Value `json:"error,omitzero"`
}

type chatChoice struct {
	Index        int          `json:"index"`
	Delta        *chatMessage `json:"delta,omitzero"`
	Message      *chatMessage `json:"message,omitzero"`
	FinishReason *string      `json:"finish_reason"`
}

// chatCounts is usage as chat reports it, cached tokens inside the prompt's.
type chatCounts struct {
	Prompt        int `json:"prompt_tokens"`
	Completion    int `json:"completion_tokens"`
	Total         int `json:"total_tokens"`
	PromptDetails struct {
		Cached     int `json:"cached_tokens"`
		CacheWrite int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails struct {
		Reasoning int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func chatCountsOf(u Usage) *chatCounts {
	c := &chatCounts{Prompt: u.Input + u.CacheRead + u.CacheWrite, Completion: u.Output}
	c.Total = c.Prompt + c.Completion
	c.PromptDetails.Cached, c.PromptDetails.CacheWrite = u.CacheRead, u.CacheWrite
	c.CompletionDetails.Reasoning = u.Reasoning

	return c
}

var chatStops = map[string]string{
	"stop": "end", "length": "length", "tool_calls": "tool", "function_call": "tool",
	"content_filter": "filter",
}

// stopOf is why an answer stopped, "" where gyrouter does not know the reason. Gemini says more
// after a colon: content_filter: RECITATION.
func stopOf(reason *string) string {
	if reason == nil {
		return ""
	}

	kind, _, _ := strings.Cut(*reason, ":")

	return chatStops[kind]
}

// broke is what an upstream's reason to stop says of an answer it could not finish. The others
// gyrouter does not know are taken for an end.
func broke(reason *string) *Error {
	if !isEnd(reason) {
		return nil
	}

	switch r := *reason; {
	case r == "insufficient_system_resource", r == "error",
		strings.Contains(r, "MALFORMED_FUNCTION_CALL"):
		return &Error{Type: "api_error", Message: "the upstream broke off its answer: " + r}
	}

	return nil
}

// isEnd is whether a reason to stop is one. Some send an empty one all along.
func isEnd(reason *string) bool { return reason != nil && *reason != "" }

type chatReader struct {
	plain   bool // thinking came in a field of its own, and its details only repeat it
	started bool
	ids     []string    // of the tool calls seen, as the upstream gave them
	calls   map[int]int // which of them is open at each index the upstream uses
	last    int         // the index a delta without one belongs to

	// The first call streams; the later ones are held, whole, until the answer stops. An
	// upstream may interleave the arguments of parallel calls, and no stream gyrouter
	// writes can go back to a call it has closed.
	live int
	held []Event // a later call and then its arguments, each by its index

	stopped bool
}

func (chatCodec) Reader() Reader {
	return &chatReader{calls: map[int]int{}, last: -1, live: -1}
}

func (rd *chatReader) Read(f Frame) []Event {
	if f.Data == nil {
		return nil
	}

	if string(f.Data) == "[DONE]" && !rd.stopped {
		return append(rd.release(), Event{Kind: "stop", Stop: rd.stop("end")})
	}

	if string(f.Data) == "[DONE]" {
		return nil
	}

	var chunk chatChunk
	if json.Unmarshal(f.Data, &chunk) != nil {
		return nil
	}

	var events []Event

	if chunk.Error.Kind() == '{' || chunk.Error.Kind() == '"' {
		return []Event{{Kind: "error", Err: ParseError(f.Data)}}
	}

	if !rd.started {
		rd.started = true
		events = append(events, Event{Kind: "start", ID: chunk.ID, Model: chunk.Model})
	}

	for _, c := range chunk.Choices {
		if c.Index != 0 {
			continue
		}

		if d := c.Delta; d != nil {
			events = append(events, rd.delta(d)...)
		}

		if err := broke(c.FinishReason); err != nil {
			return append(events, Event{Kind: "error", Err: err})
		}

		if isEnd(c.FinishReason) {
			events = append(events, rd.release()...)
			events = append(events, Event{Kind: "stop", Stop: rd.stop(stopOf(c.FinishReason))})
		}
	}

	if g := lookChat(f, false); g.Usage != nil {
		events = append(events, Event{Kind: "usage", Usage: g.Usage})
	}

	return events
}

func (rd *chatReader) delta(d *chatMessage) []Event {
	var events []Event

	thought := d.thought()
	rd.plain = rd.plain || thought != ""

	if !rd.plain {
		for _, p := range d.ReasoningDetails {
			thought += p.Text + p.Summary
		}
	}

	if thought != "" {
		events = append(events, Event{Kind: "thinking", Text: thought})
	}

	for _, p := range d.ReasoningDetails {
		if e, ok := p.event(); ok {
			events = append(events, e)
		}
	}

	events = append(events, chatSaid(d.Content)...)

	if d.Refusal != "" && str(d.Content) == "" {
		events = append(events, Event{Kind: "text", Text: d.Refusal})
	}

	for _, c := range d.ToolCalls {
		switch {
		case c.Index != nil:
			rd.last = *c.Index
		case c.ID != "" || rd.last < 0:
			rd.last++ // no index: a new id is a new call
		}

		var said []Event

		// Some give every call the same index, and only its id and name say that it is another.
		n, isOpen := rd.calls[rd.last]
		isOther := isOpen && c.Function.Name != "" && c.ID != "" && c.ID != rd.ids[n]

		if !isOpen || isOther {
			n = len(rd.ids)
			rd.ids, rd.calls[rd.last] = append(rd.ids, c.ID), n

			if s := c.Extra.Google.Signature; s != "" {
				said = append(said, Event{Kind: "signature", Text: s, Origin: Google})
			}

			id := c.ID
			if id == "" {
				id = newID("call_")
			}

			said = append(said, Event{
				Kind: "call", Index: n, Call: &Call{ID: id, Name: c.Function.Name},
			})
		}

		if c.Function.Arguments != "" {
			said = append(said, Event{Kind: "args", Index: n, Text: string(c.Function.Arguments)})
		}

		if rd.live < 0 {
			rd.live = n
		}

		if n == rd.live {
			events = append(events, said...)
		} else {
			rd.held = append(rd.held, said...)
		}
	}

	return events
}

// chatSaid is an answer's content: text, or the parts of a Mistral model that reasons.
func chatSaid(content jsontext.Value) []Event {
	if s := str(content); s != "" {
		return []Event{{Kind: "text", Text: s}}
	}

	var parts []chatPart
	_ = json.Unmarshal(content, &parts)

	var events []Event

	for _, p := range parts {
		e := Event{Kind: "text", Text: p.Text}

		if p.Type == "thinking" {
			e.Kind = "thinking"
			e.Text, _ = plain(chatBlocks(p.Thinking))
		}

		if e.Text != "" {
			events = append(events, e)
		}
	}

	return events
}

// stop is why the answer stopped, as the upstream named it; some say stop after calling a
// tool, and some say nothing at all.
func (rd *chatReader) stop(said string) string {
	rd.stopped = true

	if stop := cmp.Or(said, "end"); stop != "end" || len(rd.ids) == 0 {
		return stop
	}

	return "tool"
}

// release tells the held calls, each whole, in the order they began.
func (rd *chatReader) release() []Event {
	var events []Event

	for _, e := range rd.held {
		if e.Kind == "signature" {
			events = append(events, e)
		}

		if e.Kind != "call" {
			continue
		}

		var args strings.Builder
		for _, a := range rd.held {
			if a.Kind == "args" && a.Index == e.Index {
				args.WriteString(a.Text)
			}
		}

		events = append(events, e)
		if args.Len() > 0 {
			events = append(events, Event{Kind: "args", Index: e.Index, Text: args.String()})
		}
	}

	rd.held = nil

	return events
}

// event is a proof an upstream sent in OpenRouter's form.
func (p chatProof) event() (Event, bool) {
	origin := p.origin()

	switch {
	case p.Type == "reasoning.encrypted" && origin == Messages:
		return Event{Kind: "redacted", Text: p.Data, Origin: origin}, true
	case p.Type == "reasoning.encrypted":
		return Event{Kind: "signature", Text: p.Data, Origin: origin}, true
	case p.Signature != "":
		return Event{Kind: "signature", Text: p.Signature, Origin: origin}, true
	}

	return Event{}, false
}

func (chatCodec) Decode(body []byte) ([]Event, error) {
	var answer chatChunk
	if err := json.Unmarshal(body, &answer); err != nil || len(answer.Choices) == 0 {
		return nil, errors.New("the upstream's answer is not a chat completion")
	}

	c := answer.Choices[0]
	if c.Message == nil && stopOf(c.FinishReason) == "filter" {
		c.Message = &chatMessage{}
	}

	if c.Message == nil {
		return nil, errors.New("the upstream's answer has no message")
	}

	if err := broke(c.FinishReason); err != nil {
		return nil, errors.New(err.Message)
	}

	rd := &chatReader{started: true, calls: map[int]int{}, last: -1, live: -1}

	events := []Event{{Kind: "start", ID: answer.ID, Model: answer.Model}}

	// Each is a call of its own here, whatever its id or index says.
	for i := range c.Message.ToolCalls {
		c.Message.ToolCalls[i].Index = &i
	}

	events = append(events, rd.delta(c.Message)...)
	events = append(events, rd.release()...)

	stop := cmp.Or(stopOf(c.FinishReason), "end")
	if len(rd.ids) > 0 && stop == "end" {
		stop = "tool"
	}

	events = append(events, Event{Kind: "stop", Stop: stop})

	if g := LookBody(Chat, body); g.Usage != nil {
		events = append(events, Event{Kind: "usage", Usage: g.Usage})
	}

	return events, nil
}

var chatFinish = map[string]string{
	"end": "stop", "length": "length", "tool": "tool_calls", "filter": "content_filter",
	"refusal": "content_filter",
}

type chatWriter struct {
	chunk      chatChunk // the envelope every piece shares
	wantsUsage bool
	twin       bool // the client spells reasoning OpenRouter's way, and reads it there too
	started    bool
	thought    strings.Builder
	proofs     int
	sign       chatExtra // Google's proof of the call to come
	usage      Usage
	bare       int // the call told no arguments yet, or -1

	custom map[string]bool // the tools that take free text
	held   *chatCall       // a call of one, told whole once its text is all there
	text   strings.Builder // its arguments so far
}

func (chatCodec) Writer(r *Request) Writer {
	return &chatWriter{
		chunk: chatChunk{
			ID: newID("chatcmpl-"), Object: "chat.completion.chunk", Created: now().Unix(), Model: r.Model,
		},
		wantsUsage: r.WantsUsage,
		twin:       strings.HasPrefix(r.Effort.Field, "reasoning."),
		bare:       -1,
		custom:     customs(r),
	}
}

// customs are the names of the tools that take free text.
func customs(r *Request) map[string]bool {
	names := map[string]bool{}
	for _, t := range r.Tools {
		names[t.Name] = t.Custom
	}

	return names
}

func (w *chatWriter) piece(d chatMessage, finish *string) []byte {
	var out []byte

	if !w.started {
		w.started = true
		out = w.piece(chatMessage{Role: "assistant", Content: raw("")}, nil)
	}

	c := w.chunk
	c.Choices = []chatChoice{{Delta: &d, FinishReason: finish}}

	return append(out, sse("", raw(c))...)
}

func (w *chatWriter) Write(e Event) []byte {
	switch e.Kind {
	case "text":
		return w.piece(chatMessage{Content: raw(e.Text)}, nil)

	case "thinking":
		w.thought.WriteString(e.Text)

		d := chatMessage{ReasoningContent: e.Text}
		if w.twin {
			d.Reasoning = raw(e.Text)
		}

		return w.piece(d, nil)

	case "signature", "redacted":
		if e.Origin == Google {
			w.sign.Google.Signature = e.Text
			return nil
		}

		return w.piece(chatMessage{ReasoningDetails: []chatProof{w.proof(e)}}, nil)

	case "call":
		out := append(w.unbare(), w.release()...)

		if w.custom[e.Call.Name] {
			w.held = &chatCall{Index: &e.Index, ID: e.Call.ID, Type: "custom", Extra: w.sign}
			w.held.Custom = &chatCustom{Name: e.Call.Name}
			w.sign = chatExtra{}

			return out
		}

		call := chatCall{Index: &e.Index, ID: e.Call.ID, Type: "function", Extra: w.sign}
		call.Function.Name = e.Call.Name
		w.sign = chatExtra{}
		w.bare = e.Index

		return append(out, w.piece(chatMessage{ToolCalls: []chatCall{call}}, nil)...)

	case "args":
		if w.held != nil && e.Index == *w.held.Index {
			w.text.WriteString(e.Text)
			return nil
		}

		if e.Index == w.bare {
			w.bare = -1
		}

		return w.args(e.Index, e.Text)

	case "stop":
		finish := chatFinish[e.Stop]

		return append(append(w.unbare(), w.release()...), w.piece(chatMessage{}, &finish)...)

	case "usage":
		w.usage.Add(*e.Usage)

	case "error":
		return StreamError(Chat, *e.Err)
	}

	return nil
}

func (w *chatWriter) args(index int, text string) []byte {
	call := chatCall{Index: &index}
	call.Function.Arguments = chatArgs(text)

	return w.piece(chatMessage{ToolCalls: []chatCall{call}}, nil)
}

// release tells the held call of a free-text tool, with the text it was given.
func (w *chatWriter) release() []byte {
	if w.held == nil {
		return nil
	}

	call := *w.held
	call.Custom.Input = freeInput(w.text.String())
	w.held = nil
	w.text.Reset()

	return w.piece(chatMessage{ToolCalls: []chatCall{call}}, nil)
}

// unbare gives the call told no arguments the empty object, which a client can parse.
func (w *chatWriter) unbare() []byte {
	if w.bare < 0 {
		return nil
	}

	index := w.bare
	w.bare = -1

	return w.args(index, "{}")
}

// proof is a signature or redacted thinking in OpenRouter's form. It travels whole, with
// the thinking it vouches for, so a client can hand it back as it got it.
func (w *chatWriter) proof(e Event) chatProof {
	p := chatProof{Type: "reasoning.text", Format: proofFormats[e.Origin], Index: w.proofs}

	if e.Kind == "redacted" || e.Origin == Responses {
		p.Type, p.Data = "reasoning.encrypted", e.Text
	} else {
		p.Text, p.Signature = w.thought.String(), e.Text
	}

	w.proofs++
	w.thought.Reset()

	return p
}

func (w *chatWriter) Close() []byte {
	var out []byte

	if w.wantsUsage {
		c := w.chunk
		c.Choices, c.Usage = []chatChoice{}, chatCountsOf(w.usage)
		out = sse("", raw(c))
	}

	return append(out, sse("", []byte("[DONE]"))...)
}

func (chatCodec) Encode(r *Request, events []Event) []byte {
	answer := chatChunk{
		ID: newID("chatcmpl-"), Object: "chat.completion", Created: now().Unix(), Model: r.Model,
	}

	var (
		m      = chatMessage{Role: "assistant"}
		said   strings.Builder
		usage  Usage
		finish = "stop"
		w      chatWriter // gathers the proofs as a stream would
	)

	for _, e := range events {
		switch e.Kind {
		case "text":
			said.WriteString(e.Text)

		case "thinking":
			m.ReasoningContent += e.Text
			w.thought.WriteString(e.Text)

		case "signature", "redacted":
			if e.Origin == Google {
				w.sign.Google.Signature = e.Text
				continue
			}

			m.ReasoningDetails = append(m.ReasoningDetails, w.proof(e))

		case "call":
			call := chatCall{ID: e.Call.ID, Type: "function", Extra: w.sign}
			call.Function.Name, call.Function.Arguments = e.Call.Name, chatArgs(e.Call.Args)
			w.sign = chatExtra{}
			m.ToolCalls = append(m.ToolCalls, call)

		case "args":
			m.ToolCalls[len(m.ToolCalls)-1].Function.Arguments += chatArgs(e.Text)

		case "stop":
			finish = chatFinish[e.Stop]

		case "usage":
			usage.Add(*e.Usage)
		}
	}

	// A call told no arguments has the empty object, which a client can parse; a call of a
	// tool that takes free text has its text.
	custom := customs(r)
	for i := range m.ToolCalls {
		c := &m.ToolCalls[i]
		c.Function.Arguments = cmp.Or(c.Function.Arguments, "{}")

		if custom[c.Function.Name] {
			c.Type = "custom"
			c.Custom = &chatCustom{Name: c.Function.Name, Input: freeInput(string(c.Function.Arguments))}
			c.Function.Name, c.Function.Arguments = "", ""
		}
	}

	if strings.HasPrefix(r.Effort.Field, "reasoning.") && m.ReasoningContent != "" {
		m.Reasoning = raw(m.ReasoningContent)
	}

	m.Content = raw(said.String())
	if said.Len() == 0 && len(m.ToolCalls) > 0 {
		m.Content = jsontext.Value("null")
	}

	answer.Choices = []chatChoice{{Message: &m, FinishReason: &finish}}
	answer.Usage = chatCountsOf(usage)

	return raw(answer)
}

// sse is one event as it goes over the wire.
func sse(name string, data []byte) []byte {
	if name == "" {
		return []byte("data: " + string(data) + "\n\n")
	}

	return []byte("event: " + name + "\ndata: " + string(data) + "\n\n")
}
