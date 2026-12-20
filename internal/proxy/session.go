package proxy

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/gyohng/gyrouter/internal/shallow"
)

// session names the conversation a request belongs to. The sticky strategy keeps a
// conversation on one account, where its prompt cache is.
func (c *call) session() string {
	if c.fields == nil {
		return ""
	}

	if id := c.fields.Text("prompt_cache_key"); id != "" {
		return id
	}

	if metadata, err := shallow.Parse(c.fields.Get("metadata")); err == nil {
		if id := metadata.Text("user_id"); id != "" {
			return id
		}
	}

	for _, name := range []string{"session_id", "conversation_id", "user"} {
		if id := c.fields.Text(name); id != "" {
			return id
		}
	}

	for _, name := range []string{"x-session-id", "session_id", "x-session-affinity"} {
		if id := c.r.Header.Get(name); id != "" {
			return id
		}
	}

	return opening(c.fields)
}

// opening is what a conversation starts with — its system text and everything up to its
// first user message — and so is the same on every one of its turns.
func opening(o *shallow.Object) string {
	start := string(o.Get("system")) + string(o.Get("instructions"))

	for _, name := range []string{"messages", "input"} {
		list := o.Get(name)
		if list.Kind() != '[' {
			start += string(list) // the input of a Responses request may be plain text
			continue
		}

		dec := jsontext.NewDecoder(bytes.NewReader(list))
		dec.ReadToken()

		for dec.PeekKind() == '{' {
			item, err := dec.ReadValue()
			if err != nil {
				break
			}

			var message struct {
				Role    string         `json:"role"`
				Content jsontext.Value `json:"content"`
			}

			if json.Unmarshal(item, &message) != nil {
				continue
			}

			start += said(message.Content)

			if message.Role == "user" {
				return start
			}
		}
	}

	return start
}

// said is the text of a message. A cache breakpoint sits on the first message only while
// it is also the last, so the blocks' other fields are left out of it.
func said(content jsontext.Value) string {
	var blocks []struct {
		Text string `json:"text"`
	}

	if json.Unmarshal(content, &blocks) != nil {
		return string(content)
	}

	var text strings.Builder
	for _, b := range blocks {
		text.WriteString(b.Text)
	}

	return text.String()
}
