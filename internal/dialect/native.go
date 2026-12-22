package dialect

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/shallow"
)

// WordFiles writes out the text files in a body as their words, for a model that takes no
// files, and leaves the rest of the body as its client wrote it.
func WordFiles(o *shallow.Object) {
	for _, key := range []string{"input", "messages"} {
		if o.Has(key) {
			o.Set(key, wordFiles(o.Get(key)))
		}
	}
}

// wordFiles goes through messages, their parts, and what tools answered.
func wordFiles(v jsontext.Value) jsontext.Value {
	if v.Kind() == '[' {
		var items []jsontext.Value
		_ = json.Unmarshal(v, &items)

		for i, item := range items {
			items[i] = wordFiles(item)
		}

		return raw(items)
	}

	o, err := shallow.Parse(v)
	if err != nil {
		return v
	}

	if s, ok := nativeFile(v).titled(); ok {
		kind := "text"
		if o.Text("type") == "input_file" {
			kind = "input_text"
		}

		s = strings.TrimPrefix(o.Text("context")+"\n\n"+s, "\n\n")

		for _, key := range []string{
			"file", "file_data", "filename", "source", "title", "context", "citations",
		} {
			o.Delete(key)
		}

		o.SetValue("type", kind)
		o.SetValue("text", s)
	}

	for _, key := range []string{"content", "output"} {
		if o.Get(key).Kind() == '[' {
			o.Set(key, wordFiles(o.Get(key)))
		}
	}

	return o.Bytes()
}

// nativeFile is the file a part of any dialect carries, or nil.
func nativeFile(part jsontext.Value) *Media {
	var p struct {
		Type   string          `json:"type"`
		File   *chatFile       `json:"file"`
		Source *messagesSource `json:"source"`
		Title  string          `json:"title"`

		FileData string `json:"file_data"`
		Filename string `json:"filename"`
	}
	_ = json.Unmarshal(part, &p)

	switch {
	case p.Type == "file" && p.File != nil:
		return fileMedia(p.File.FileData, p.File.Filename, p.File.FileID)
	case p.Type == "input_file":
		return fileMedia(p.FileData, p.Filename, "")
	case p.Type == "document" && p.Source != nil && p.Source.Type == "base64":
		m := p.Source.media()
		m.Name = p.Title

		return m
	}

	return nil
}

// Unthink takes another vendor's thinking, known by the router's mark, out of a messages or
// responses body on its way to a vendor that would refuse it, and reports whether there was
// any. The vendor's own bears no mark, and goes only with all.
func Unthink(o *shallow.Object, all bool) bool {
	if unthink(o, "input", all) {
		return true
	}

	var messages, left []jsontext.Value
	_ = json.Unmarshal(o.Get("messages"), &messages)

	found := false

	for _, m := range messages {
		message, err := shallow.Parse(m)
		if err == nil && unthink(message, "content", all) {
			found = true
			m = message.Bytes()

			if string(message.Get("content")) == "[]" {
				continue // it was cut short before it said anything
			}
		}

		left = append(left, m)
	}

	if found {
		o.Set("messages", raw(left))
	}

	return found
}

// unthink takes the thinking out of one list.
func unthink(o *shallow.Object, key string, all bool) bool {
	var items []jsontext.Value
	if !all && !bytes.Contains(o.Get(key), []byte(`"gy:`)) ||
		json.Unmarshal(o.Get(key), &items) != nil {
		return false
	}

	left := slices.DeleteFunc(slices.Clone(items), func(item jsontext.Value) bool {
		var is struct {
			Type      string `json:"type"`
			Signature string `json:"signature"`
			Encrypted string `json:"encrypted_content"`
		}
		_ = json.Unmarshal(item, &is)

		switch is.Type {
		case "thinking", "reasoning":
			return all || strings.HasPrefix(is.Signature+is.Encrypted, "gy:")
		case "redacted_thinking":
			return all
		}

		return false
	})

	if len(left) == len(items) {
		return false
	}

	o.Set(key, raw(left))

	return true
}

// HoistTools moves the tools that system messages of a chat body bring along the
// conversation to the top, where every vendor reads them: only Kimi takes them in a message.
func HoistTools(o *shallow.Object) {
	var messages, left []jsontext.Value
	if !bytes.Contains(o.Get("messages"), []byte(`"tools"`)) ||
		json.Unmarshal(o.Get("messages"), &messages) != nil {
		return
	}

	var tools []jsontext.Value
	_ = json.Unmarshal(o.Get("tools"), &tools)

	found := false

	for _, m := range messages {
		message, err := shallow.Parse(m)
		if err != nil || message.Text("role") != "system" || !message.Has("tools") {
			left = append(left, m)
			continue
		}

		var more []jsontext.Value
		_ = json.Unmarshal(message.Get("tools"), &more)

		for _, tool := range more {
			same := func(old jsontext.Value) bool { return toolName(old) == toolName(tool) }
			tools = append(slices.DeleteFunc(tools, same), tool)
		}

		found = true
		message.Delete("tools")

		if message.Get("content").Kind() == '[' || message.Text("content") != "" {
			left = append(left, message.Bytes())
		}
	}

	if found {
		o.Set("tools", raw(tools))
		o.Set("messages", raw(left))
	}
}

func toolName(tool jsontext.Value) string {
	var t chatTool
	_ = json.Unmarshal(tool, &t)

	if t.Custom != nil {
		return t.Custom.Name
	}

	return t.Function.Name
}

// ShortCalls gives the tool calls of a chat message, or the one it answers, the ids Mistral
// takes: nine letters and digits, the same for a call and its result.
func ShortCalls(message *shallow.Object) bool {
	if id := message.Text("tool_call_id"); id != "" {
		message.SetValue("tool_call_id", nineID(id))
		return true
	}

	var calls []jsontext.Value
	if json.Unmarshal(message.Get("tool_calls"), &calls) != nil || len(calls) == 0 {
		return false
	}

	for i, c := range calls {
		if call, err := shallow.Parse(c); err == nil {
			call.SetValue("id", nineID(call.Text("id")))
			calls[i] = call.Bytes()
		}
	}

	message.Set("tool_calls", raw(calls))

	return true
}

// Rethink gives a reply in a chat body its thinking under the name DeepSeek and Kimi look for,
// and reports whether it had to. One that came without, as from another model, gets a blank:
// Kimi takes an empty string for none.
func Rethink(message *shallow.Object) bool {
	var m chatMessage
	if json.Unmarshal(message.Bytes(), &m) != nil || m.Role != "assistant" || m.ReasoningContent != "" {
		return false
	}

	message.SetValue("reasoning_content", cmp.Or(m.thought(), " "))

	return true
}

// LinkFiles turns the files of a chat message into links, to their data or the web, and reports
// whether there were any: Gemini reads a PDF from an image_url, and knows no file part.
func LinkFiles(message *shallow.Object) bool {
	var parts []jsontext.Value
	_ = json.Unmarshal(message.Get("content"), &parts)

	linked := false

	for i, p := range parts {
		if m := nativeFile(p); m != nil && m.dataURL() != "" {
			parts[i] = raw(chatPart{Type: "image_url", ImageURL: &chatLink{URL: m.dataURL()}})
			linked = true
		}
	}

	if linked {
		message.Set("content", raw(parts))
	}

	return linked
}

// Sign gives the calls in a chat body that another model made the stand-in Google documents
// for them, as Gemini takes no call back without a proof. Of calls made together only the
// first has one.
func Sign(o *shallow.Object) {
	var messages []jsontext.Value
	_ = json.Unmarshal(o.Get("messages"), &messages)

	for i, m := range messages {
		message, err := shallow.Parse(m)
		if err != nil {
			continue
		}

		var calls []jsontext.Value
		if json.Unmarshal(message.Get("tool_calls"), &calls) != nil || len(calls) == 0 {
			continue
		}

		first, err := shallow.Parse(calls[0])
		if err != nil || first.Has("extra_content") {
			continue
		}

		var extra chatExtra
		extra.Google.Signature = "skip_thought_signature_validator"
		first.SetValue("extra_content", extra)

		calls[0] = first.Bytes()
		message.Set("tool_calls", raw(calls))
		messages[i] = message.Bytes()
	}

	o.Set("messages", raw(messages))
}
