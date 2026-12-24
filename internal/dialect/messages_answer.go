package dialect

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
)

var messagesStops = map[string]string{
	"end_turn": "end", "stop_sequence": "end", "pause_turn": "end", "max_tokens": "length",
	"model_context_window_exceeded": "length", "tool_use": "tool", "refusal": "refusal",
}

// messagesEvent is any event of a Messages stream.
type messagesEvent struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message struct {
		ID    string `json:"id"`
		Model string `json:"model"`
	} `json:"message"`
	ContentBlock messagesBlock `json:"content_block"`
	Delta        struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
}

type messagesReader struct {
	calls map[int]int // content block index → which tool call
}

func (messagesCodec) Reader() Reader { return &messagesReader{calls: map[int]int{}} }

func (rd *messagesReader) Read(f Frame) []Event {
	if f.Data == nil {
		return nil
	}

	var ev messagesEvent
	if json.Unmarshal(f.Data, &ev) != nil {
		return nil
	}

	var events []Event

	switch ev.Type {
	case "error":
		return []Event{{Kind: "error", Err: ParseError(f.Data)}}

	case "message_start":
		events = append(events, Event{Kind: "start", ID: ev.Message.ID, Model: ev.Message.Model})

	case "content_block_start":
		events = append(events, rd.block(ev.Index, ev.ContentBlock)...)

	case "content_block_delta":
		d := ev.Delta

		switch d.Type {
		case "text_delta":
			events = append(events, Event{Kind: "text", Text: d.Text})
		case "thinking_delta":
			events = append(events, Event{Kind: "thinking", Text: d.Thinking})
		case "signature_delta":
			events = append(events, Event{Kind: "signature", Text: d.Signature, Origin: Messages})
		case "input_json_delta":
			if n, ok := rd.calls[ev.Index]; ok && d.PartialJSON != "" {
				events = append(events, Event{Kind: "args", Index: n, Text: d.PartialJSON})
			}
		}

	case "message_delta":
		if reason := ev.Delta.StopReason; reason != "" {
			events = append(events, Event{Kind: "stop", Stop: cmp.Or(messagesStops[reason], "end")})
		}
	}

	if g := lookMessages(f); g.Usage != nil {
		events = append(events, Event{Kind: "usage", Usage: g.Usage})
	}

	return events
}

// block is what the start of a content block says, or the whole of one in an answer that
// did not stream.
func (rd *messagesReader) block(index int, b messagesBlock) []Event {
	var events []Event

	switch b.Type {
	case "text":
		if b.Text != "" {
			events = append(events, Event{Kind: "text", Text: b.Text})
		}

	case "thinking":
		if t := b.thought(); t != "" {
			events = append(events, Event{Kind: "thinking", Text: t})
		}

		if b.Signature != "" {
			events = append(events, Event{Kind: "signature", Text: b.Signature, Origin: Messages})
		}

	case "redacted_thinking":
		events = append(events, Event{Kind: "redacted", Text: b.Data, Origin: Messages})

	case "tool_use":
		n := len(rd.calls)
		rd.calls[index] = n
		events = append(events, Event{Kind: "call", Index: n, Call: &Call{ID: b.ID, Name: b.Name}})

		if args := string(b.Input); args != "" && args != "{}" {
			events = append(events, Event{Kind: "args", Index: n, Text: args})
		}
	}

	return events
}

// messagesAnswer is a whole answer, and the message inside message_start.
type messagesAnswer struct {
	ID           string         `json:"id"`
	Type         string         `json:"type"`
	Role         string         `json:"role"`
	Model        string         `json:"model"`
	Content      []any          `json:"content"`
	StopReason   *string        `json:"stop_reason"`
	StopSequence *string        `json:"stop_sequence"`
	Usage        messagesCounts `json:"usage"`
}

type messagesCounts struct {
	Input      int `json:"input_tokens"`
	CacheWrite int `json:"cache_creation_input_tokens"`
	CacheRead  int `json:"cache_read_input_tokens"`
	Output     int `json:"output_tokens"`
}

func messagesCountsOf(u Usage) messagesCounts {
	return messagesCounts{
		Input: u.Input, CacheWrite: u.CacheWrite, CacheRead: u.CacheRead, Output: u.Output,
	}
}

func (messagesCodec) Decode(body []byte) ([]Event, error) {
	var answer struct {
		ID         string          `json:"id"`
		Type       string          `json:"type"`
		Model      string          `json:"model"`
		Content    []messagesBlock `json:"content"`
		StopReason *string         `json:"stop_reason"`
	}

	if err := json.Unmarshal(body, &answer); err != nil || answer.Type != "message" {
		return nil, errors.New("the upstream's answer is not a message")
	}

	rd := &messagesReader{calls: map[int]int{}}
	events := []Event{{Kind: "start", ID: answer.ID, Model: answer.Model}}

	for i, b := range answer.Content {
		events = append(events, rd.block(i, b)...)
	}

	stop := "end"
	if answer.StopReason != nil {
		stop = cmp.Or(messagesStops[*answer.StopReason], "end")
	}

	events = append(events, Event{Kind: "stop", Stop: stop})

	if g := LookBody(Messages, body); g.Usage != nil {
		events = append(events, Event{Kind: "usage", Usage: g.Usage})
	}

	return events, nil
}

var messagesFinish = map[string]string{
	"end": "end_turn", "length": "max_tokens", "tool": "tool_use", "filter": "refusal",
	"refusal": "refusal",
}

type messagesWriter struct {
	answer  messagesAnswer
	started bool
	open    string // the kind of the content block being written, "" between blocks
	signed  bool   // the block is thinking, and its signature is written
	index   int    // of the next content block
	stop    string
	usage   Usage
}

func (messagesCodec) Writer(r *Request) Writer {
	return &messagesWriter{
		answer: messagesAnswer{
			ID: newID("msg_"), Type: "message", Role: "assistant", Model: r.Model, Content: []any{},
		},
		stop: "end_turn",
	}
}

func (w *messagesWriter) Write(e Event) []byte {
	switch e.Kind {
	case "start":
		return nil
	case "usage":
		w.usage.Add(*e.Usage)
		return nil
	case "stop":
		w.stop = messagesFinish[e.Stop]
		return nil
	case "error":
		return StreamError(Messages, *e.Err)
	}

	out := w.start()

	delta := func(kind, field, value string) {
		out = append(out, w.delta(kind, field, value)...)
	}

	switch e.Kind {
	case "text":
		out = append(out, w.begin("text", `{"type":"text","text":""}`)...)
		delta("text_delta", "text", e.Text)

	case "thinking":
		out = append(out, w.begin("thinking", `{"type":"thinking","thinking":"","signature":""}`)...)
		delta("thinking_delta", "thinking", e.Text)

	case "signature":
		out = append(out, w.begin("thinking", `{"type":"thinking","thinking":"","signature":""}`)...)
		delta("signature_delta", "signature", proof(e.Text, e.Origin, Messages))
		w.signed = true
		out = append(out, w.end()...)

	case "redacted":
		out = append(out, w.end()...)
		block := raw(messagesBlock{Type: "redacted_thinking", Data: e.Text})
		out = append(out, w.begin("redacted", string(block))...)
		out = append(out, w.end()...)

	case "call":
		out = append(out, w.end()...)
		block := fmt.Sprintf(`{"type":"tool_use","id":%s,"name":%s,"input":{}}`,
			raw(plainID(e.Call.ID)), raw(e.Call.Name))
		out = append(out, w.begin("call", block)...)

	case "args":
		delta("input_json_delta", "partial_json", e.Text)
	}

	return out
}

// start opens the answer. It waits for the first output, so that it can carry the input's
// token counts when the upstream has already said them.
func (w *messagesWriter) start() []byte {
	if w.started {
		return nil
	}

	w.started = true
	w.answer.Usage = messagesCountsOf(w.usage)

	opening := fmt.Appendf(nil, `{"type":"message_start","message":%s}`, raw(w.answer))

	return sse("message_start", opening)
}

// begin opens a content block of the kind, unless one is open already.
func (w *messagesWriter) begin(kind, block string) []byte {
	if w.open == kind {
		return nil
	}

	out := w.end()
	w.open, w.signed = kind, false
	w.index++

	return append(out, sse("content_block_start", fmt.Appendf(nil,
		`{"type":"content_block_start","index":%d,"content_block":%s}`, w.index-1, block))...)
}

func (w *messagesWriter) end() []byte {
	if w.open == "" {
		return nil
	}

	var out []byte
	if w.open == "thinking" && !w.signed {
		out = w.delta("signature_delta", "signature", unsigned)
	}

	w.open = ""

	closing := fmt.Appendf(nil, `{"type":"content_block_stop","index":%d}`, w.index-1)

	return append(out, sse("content_block_stop", closing)...)
}

func (w *messagesWriter) delta(kind, field, value string) []byte {
	return sse("content_block_delta", fmt.Appendf(nil,
		`{"type":"content_block_delta","index":%d,"delta":{"type":%q,%q:%s}}`,
		w.index-1, kind, field, raw(value)))
}

func (w *messagesWriter) Close() []byte {
	out := append(w.start(), w.end()...) // an answer with nothing in it still has to open

	out = append(out, sse("message_delta", fmt.Appendf(nil,
		`{"type":"message_delta","delta":{"stop_reason":%q,"stop_sequence":null},"usage":%s}`,
		w.stop, raw(messagesCountsOf(w.usage))))...)

	return append(out, sse("message_stop", []byte(`{"type":"message_stop"}`))...)
}

func (messagesCodec) Encode(r *Request, events []Event) []byte {
	var (
		blocks []messagesBlock
		usage  Usage
		stop   = "end_turn"
	)

	// last returns the block being gathered if it is of the kind, or a new one.
	last := func(kind string) *messagesBlock {
		if n := len(blocks); n == 0 || blocks[n-1].Type != kind {
			blocks = append(blocks, messagesBlock{Type: kind})
		}

		return &blocks[len(blocks)-1]
	}

	for _, e := range events {
		switch e.Kind {
		case "text":
			last("text").Text += e.Text
		case "thinking":
			t := last("thinking")
			t.Thinking = new(t.thought() + e.Text)
		case "signature":
			last("thinking").Signature = proof(e.Text, e.Origin, Messages)
			blocks = append(blocks, messagesBlock{}) // the next thinking is a block of its own
		case "redacted":
			blocks = append(blocks, messagesBlock{Type: "redacted_thinking", Data: e.Text})
		case "call":
			b := messagesBlock{Type: "tool_use", ID: plainID(e.Call.ID), Name: e.Call.Name}
			blocks = append(blocks, b)
		case "args":
			blocks[len(blocks)-1].Input = append(blocks[len(blocks)-1].Input, e.Text...)
		case "stop":
			stop = messagesFinish[e.Stop]
		case "usage":
			usage.Add(*e.Usage)
		}
	}

	answer := messagesAnswer{
		ID: newID("msg_"), Type: "message", Role: "assistant", Model: r.Model, Content: []any{},
		StopReason: &stop, Usage: messagesCountsOf(usage),
	}

	// Text and thinking are written with every field, empty or not: clients expect them.
	for _, b := range blocks {
		switch b.Type {
		case "":
		case "text":
			answer.Content = append(answer.Content, struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{b.Type, b.Text})
		case "thinking":
			answer.Content = append(answer.Content, struct {
				Type      string `json:"type"`
				Thinking  string `json:"thinking"`
				Signature string `json:"signature"`
			}{b.Type, b.thought(), cmp.Or(b.Signature, unsigned)})
		default:
			if b.Type == "tool_use" && len(b.Input) == 0 {
				b.Input = jsontext.Value("{}")
			}

			// Input that is not JSON would void the answer. A call the output cap cut short is left
			// out; one the model wrote badly goes without, for the tool to refuse.
			if b.Type == "tool_use" && !b.Input.IsValid() {
				if stop != "tool_use" {
					continue
				}

				b.Input = jsontext.Value("{}")
			}

			answer.Content = append(answer.Content, b)
		}
	}

	return raw(answer)
}
