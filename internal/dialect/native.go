package dialect

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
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
