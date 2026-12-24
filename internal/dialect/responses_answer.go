package dialect

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
)

// responsesEvent is any event of a Responses stream.
type responsesEvent struct {
	Type         string        `json:"type"`
	OutputIndex  int           `json:"output_index"`
	SummaryIndex int           `json:"summary_index"`
	Delta        string        `json:"delta"`
	Item         responsesItem `json:"item"`
	Response     struct {
		ID                string          `json:"id"`
		Model             string          `json:"model"`
		Status            string          `json:"status"`
		Output            []responsesItem `json:"output"`
		IncompleteDetails *struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
	} `json:"response"`
}

type responsesReader struct {
	calls  map[int]int  // output index → which tool call
	argued map[int]bool // calls whose arguments arrived as deltas
	bare   []string     // reasoning items that came without their encrypted content
	said   bool         // a message came, and no call since
}

func (responsesCodec) Reader() Reader {
	return &responsesReader{calls: map[int]int{}, argued: map[int]bool{}}
}

func (rd *responsesReader) Read(f Frame) []Event {
	if f.Data == nil {
		return nil
	}

	var ev responsesEvent
	if json.Unmarshal(f.Data, &ev) != nil {
		return nil
	}

	at := ev.OutputIndex

	switch ev.Type {
	case "error", "response.failed":
		return []Event{{Kind: "error", Err: ParseError(f.Data)}}

	case "response.created":
		return []Event{{Kind: "start", ID: ev.Response.ID, Model: ev.Response.Model}}

	case "response.output_text.delta", "response.refusal.delta":
		return []Event{{Kind: "text", Text: ev.Delta}}

	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		return []Event{{Kind: "thinking", Text: ev.Delta}}

	case "response.reasoning_summary_part.added":
		if ev.SummaryIndex > 0 {
			return []Event{{Kind: "thinking", Text: "\n\n"}}
		}

	case "response.output_item.added":
		return rd.opened(at, ev.Item)

	case "response.function_call_arguments.delta":
		return rd.args(at, ev.Delta)

	case "response.custom_tool_call_input.delta":
		return rd.args(at, inString(ev.Delta))

	case "response.output_item.done":
		return rd.closed(at, ev.Item)

	case "response.completed", "response.incomplete":
		// Azure may state the encrypted content of its reasoning only here.
		var events []Event
		for _, it := range ev.Response.Output {
			if it.Type == "reasoning" && slices.Contains(rd.bare, it.ID) {
				events = append(events, rd.closed(at, it)...)
			}
		}

		events = append(events, Event{Kind: "stop", Stop: rd.stop(ev)})
		if g := lookResponses(f); g.Usage != nil {
			events = append(events, Event{Kind: "usage", Usage: g.Usage})
		}

		return events
	}

	return nil
}

// opened is what the arrival of an output item says. A custom tool takes free text; it
// leaves here as a call with one string argument, input, which the text is streamed into.
func (rd *responsesReader) opened(at int, it responsesItem) []Event {
	// Two messages of one answer are apart here, and one text for most clients.
	if it.Type == "message" {
		isSecond := rd.said
		rd.said = true

		if isSecond {
			return []Event{{Kind: "text", Text: "\n\n"}}
		}
	}

	if it.Type != "function_call" && it.Type != "custom_tool_call" {
		return nil
	}

	rd.said = false
	n := len(rd.calls)
	rd.calls[at] = n

	events := []Event{{Kind: "call", Index: n, Call: &Call{ID: it.CallID, Name: it.Name}}}
	if it.Type == "custom_tool_call" {
		events = append(events, Event{Kind: "args", Index: n, Text: `{"input":"`})
	}

	return events
}

// args is a piece of a call's arguments. Those of a call nobody announced wait for its end,
// which states them whole.
func (rd *responsesReader) args(at int, text string) []Event {
	n, ok := rd.calls[at]
	if !ok {
		return nil
	}

	rd.argued[at] = true

	return []Event{{Kind: "args", Index: n, Text: text}}
}

func (rd *responsesReader) closed(at int, it responsesItem) []Event {
	n, ok := rd.calls[at]
	if !ok && (it.Type == "function_call" || it.Type == "custom_tool_call") {
		return append(rd.opened(at, it), rd.closed(at, it)...)
	}

	switch it.Type {
	case "reasoning":
		if it.EncryptedContent != "" {
			return []Event{{Kind: "signature", Text: it.ID + ":" + it.EncryptedContent, Origin: Responses}}
		}

		rd.bare = append(rd.bare, it.ID)

	case "function_call":
		// Some upstreams send the arguments only here, whole.
		if args := str(it.Arguments); !rd.argued[at] && args != "" {
			return []Event{{Kind: "args", Index: n, Text: args}}
		}

	case "custom_tool_call":
		var events []Event
		if !rd.argued[at] && it.Input != nil {
			events = append(events, Event{Kind: "args", Index: n, Text: inString(*it.Input)})
		}

		return append(events, Event{Kind: "args", Index: n, Text: `"}`})
	}

	return nil
}

// inString is text as it stands inside a JSON string.
func inString(s string) string {
	quoted := string(raw(s))

	return quoted[1 : len(quoted)-1]
}

func (responsesCodec) Decode(body []byte) ([]Event, error) {
	var answer responsesEvent
	if err := json.Unmarshal(body, &answer.Response); err != nil || answer.Response.Output == nil {
		return nil, errors.New("the upstream's answer is not a response")
	}

	rd := &responsesReader{calls: map[int]int{}, argued: map[int]bool{}}
	events := []Event{{Kind: "start", ID: answer.Response.ID, Model: answer.Response.Model}}

	for i, it := range answer.Response.Output {
		events = append(events, rd.opened(i, it)...)

		switch it.Type {
		case "message":
			for _, b := range responsesBlocks(it.Content) {
				events = append(events, Event{Kind: "text", Text: b.Text})
			}

		case "reasoning":
			// An open model has its thinking itself, and no summary of it.
			var parts []responsesPart
			if it.Summary != nil && len(*it.Summary) > 0 {
				parts = *it.Summary
			} else {
				_ = json.Unmarshal(it.Content, &parts)
			}

			for j, p := range parts {
				gap := strings.Repeat("\n\n", min(j, 1))
				events = append(events, Event{Kind: "thinking", Text: gap + p.Text})
			}
		}

		events = append(events, rd.closed(i, it)...)
	}

	events = append(events, Event{Kind: "stop", Stop: rd.stop(answer)})

	if g := LookBody(Responses, body); g.Usage != nil {
		events = append(events, Event{Kind: "usage", Usage: g.Usage})
	}

	return events, nil
}

// stop is why the answer ended.
func (rd *responsesReader) stop(ev responsesEvent) string {
	switch d := ev.Response.IncompleteDetails; {
	case d != nil && d.Reason == "content_filter":
		return "filter"
	case d != nil:
		return "length"
	case len(rd.calls) > 0:
		return "tool"
	}

	return "end"
}

// responsesWriter writes an answer as Responses events. The format repeats itself: every
// item is announced, filled by deltas, then stated again whole, and the closing event
// states the entire response once more — so the writer keeps what it has sent.
type responsesWriter struct {
	tools   map[string]Tool
	seq     int
	started bool

	response map[string]any
	output   []any

	kind  string // of the item being written: "", message, reasoning, call
	item  map[string]any
	said  strings.Builder // its text, summary or arguments so far
	stop  string
	usage Usage
}

func (responsesCodec) Writer(r *Request) Writer {
	w := &responsesWriter{tools: map[string]Tool{}, stop: "end"}

	for _, t := range r.Tools {
		w.tools[t.Name] = t
	}

	w.response = map[string]any{
		"id": newID("resp_"), "object": "response", "created_at": now().Unix(), "model": r.Model,
		"status": "in_progress", "error": nil, "incomplete_details": nil, "output": []any{},
		"parallel_tool_calls": true, "tool_choice": "auto", "tools": []any{}, "store": false,
		"metadata": map[string]any{}, "usage": nil,
	}

	return w
}

// event is one event on the wire: numbered, its fields in a stable order.
func (w *responsesWriter) event(name string, fields map[string]any) []byte {
	fields["type"] = name
	fields["sequence_number"] = w.seq
	w.seq++

	data, _ := json.Marshal(fields, json.Deterministic(true))

	return sse(name, data)
}

func (w *responsesWriter) Write(e Event) []byte {
	switch e.Kind {
	case "start":
		return nil
	case "usage":
		w.usage.Add(*e.Usage)
		return nil
	case "stop":
		w.stop = e.Stop
		return nil
	case "error":
		return StreamError(Responses, *e.Err)
	}

	var out []byte

	if !w.started {
		w.started = true
		out = append(out, w.event("response.created", map[string]any{"response": w.response})...)
		out = append(out, w.event("response.in_progress", map[string]any{"response": w.response})...)
	}

	// part is a delta event of the open item.
	part := func(name string, fields map[string]any) {
		fields["item_id"], fields["output_index"] = w.item["id"], len(w.output)
		out = append(out, w.event(name, fields)...)
	}

	switch e.Kind {
	case "text":
		if w.kind != "message" {
			out = append(out, w.end()...)
			out = append(out, w.begin("message", map[string]any{
				"id": newID("msg_"), "type": "message", "role": "assistant", "status": "in_progress",
				"content": []any{},
			})...)
			part("response.content_part.added", map[string]any{"content_index": 0, "part": textPart("")})
		}

		w.said.WriteString(e.Text)
		part("response.output_text.delta", map[string]any{"content_index": 0, "delta": e.Text})

	case "thinking", "signature", "redacted":
		if w.kind != "reasoning" || e.Kind == "redacted" {
			out = append(out, w.end()...)
			out = append(out, w.begin("reasoning", map[string]any{
				"id": newID("rs_"), "type": "reasoning", "summary": []any{},
			})...)
		}

		switch e.Kind {
		case "thinking":
			if w.said.Len() == 0 {
				part("response.reasoning_summary_part.added", map[string]any{
					"summary_index": 0, "part": map[string]any{"type": "summary_text", "text": ""},
				})
			}

			w.said.WriteString(e.Text)
			part("response.reasoning_summary_text.delta",
				map[string]any{"summary_index": 0, "delta": e.Text})

		case "redacted":
			w.item["encrypted_content"] = "gy:redacted:" + e.Text
			out = append(out, w.end()...)

		case "signature":
			w.item["encrypted_content"] = proof(e.Text, e.Origin, Responses)

			// A proof of Responses' own is the id of its item and the encrypted reasoning.
			if id, encrypted, ok := strings.Cut(e.Text, ":"); ok && e.Origin == Responses {
				w.item["id"], w.item["encrypted_content"] = id, encrypted
			}

			out = append(out, w.end()...)
		}

	case "call":
		out = append(out, w.end()...)

		tool := w.tools[e.Call.Name]
		name := cmp.Or(tool.Own, e.Call.Name)

		item := map[string]any{
			"id": newID("fc_"), "type": "function_call", "status": "in_progress",
			"call_id": plainID(e.Call.ID), "name": name, "arguments": "",
		}

		if tool.Custom {
			item = map[string]any{
				"id": newID("ctc_"), "type": "custom_tool_call", "status": "in_progress",
				"call_id": plainID(e.Call.ID), "name": name, "input": "",
			}
		}

		if tool.Space != "" {
			item["namespace"] = tool.Space
		}

		out = append(out, w.begin("call", item)...)

	case "args":
		w.said.WriteString(e.Text)

		// Free text arrives wrapped in JSON, and is passed on once it can be unwrapped. Until then
		// a client that hears nothing for minutes would give up.
		if w.item["type"] == "function_call" {
			part("response.function_call_arguments.delta", map[string]any{"delta": e.Text})
		} else {
			part("response.custom_tool_call_input.delta", map[string]any{"delta": ""})
		}
	}

	return out
}

func textPart(s string) map[string]any {
	return map[string]any{"type": "output_text", "text": s, "annotations": []any{}}
}

func (w *responsesWriter) begin(kind string, item map[string]any) []byte {
	w.kind, w.item = kind, item

	return w.event("response.output_item.added",
		map[string]any{"output_index": len(w.output), "item": item})
}

// end states the open item whole and closes it.
func (w *responsesWriter) end() []byte {
	if w.kind == "" {
		return nil
	}

	var out []byte

	said := w.said.String()
	at := map[string]any{"item_id": w.item["id"], "output_index": len(w.output)}

	// done is a closing event of the item, with its fields beside where it sits.
	done := func(name string, fields map[string]any) {
		for k, v := range at {
			fields[k] = v
		}

		out = append(out, w.event(name, fields)...)
	}

	status := "completed"

	if w.kind == "reasoning" && w.item["encrypted_content"] == nil {
		w.item["encrypted_content"] = unsigned
	}

	switch {
	case w.kind == "message":
		w.item["content"] = []any{textPart(said)}
		done("response.output_text.done", map[string]any{"content_index": 0, "text": said})
		done("response.content_part.done", map[string]any{"content_index": 0, "part": textPart(said)})

	case w.kind == "reasoning" && said != "":
		summary := map[string]any{"type": "summary_text", "text": said}
		w.item["summary"] = []any{summary}
		done("response.reasoning_summary_text.done", map[string]any{"summary_index": 0, "text": said})
		done("response.reasoning_summary_part.done", map[string]any{"summary_index": 0, "part": summary})

	case w.item["type"] == "function_call":
		args := cmp.Or(said, "{}")
		if !jsontext.Value(args).IsValid() || said == "" && w.stop == "length" {
			status = "incomplete" // cut short by the output cap
		}

		w.item["arguments"] = args
		done("response.function_call_arguments.done", map[string]any{"arguments": w.item["arguments"]})

	case w.item["type"] == "custom_tool_call":
		var args struct {
			Input string `json:"input"`
		}
		if json.Unmarshal([]byte(said), &args) != nil {
			status = "incomplete"
		}

		w.item["input"] = args.Input
		done("response.custom_tool_call_input.delta", map[string]any{"delta": args.Input})
		done("response.custom_tool_call_input.done", map[string]any{"input": args.Input})
	}

	if w.kind != "reasoning" {
		w.item["status"] = status
	}

	out = append(out, w.event("response.output_item.done", map[string]any{
		"output_index": len(w.output), "item": w.item,
	})...)

	w.output = append(w.output, w.item)
	w.kind, w.item = "", nil
	w.said.Reset()

	return out
}

// responsesCuts are the stops that leave an answer incomplete.
var responsesCuts = map[string]string{
	"length": "max_output_tokens", "filter": "content_filter", "refusal": "content_filter",
}

func (w *responsesWriter) Close() []byte {
	var out []byte

	if !w.started { // an answer with nothing in it still has to open
		w.started = true
		out = append(out, w.event("response.created", map[string]any{"response": w.response})...)
	}

	out = append(out, w.end()...)

	name := "response.completed"
	w.response["status"] = "completed"

	if reason := responsesCuts[w.stop]; reason != "" {
		name, w.response["status"] = "response.incomplete", "incomplete"
		w.response["incomplete_details"] = map[string]any{"reason": reason}
	}

	u := w.usage
	in := u.Input + u.CacheRead + u.CacheWrite

	w.response["output"] = w.output
	w.response["usage"] = map[string]any{
		"input_tokens": in,
		"input_tokens_details": map[string]any{
			"cached_tokens": u.CacheRead, "cache_write_tokens": u.CacheWrite,
		},
		"output_tokens":         u.Output,
		"output_tokens_details": map[string]any{"reasoning_tokens": u.Reasoning},
		"total_tokens":          in + u.Output,
	}

	return append(out, w.event(name, map[string]any{"response": w.response})...)
}

// Encode runs the events through a writer and keeps what its closing event states: the
// whole response.
func (c responsesCodec) Encode(r *Request, events []Event) []byte {
	w := c.Writer(r).(*responsesWriter)

	for _, e := range events {
		w.Write(e)
	}

	w.Close()

	out, _ := json.Marshal(w.response, json.Deterministic(true))

	return out
}
