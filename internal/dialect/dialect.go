// Package dialect knows the three wire formats a request can arrive in and leave in:
// OpenAI Chat Completions, OpenAI Responses and Anthropic Messages. A fourth, the legacy
// completions API, only arrives.
package dialect

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"html"
	"regexp"
	"strings"

	"github.com/gyohng/gyrouter/internal/shallow"
)

const (
	Chat        = "chat"
	Responses   = "responses"
	Messages    = "messages"
	Completions = "completions"
)

// Usage is token counts in one shape. Input never includes cached tokens.
type Usage struct {
	Input, Output, CacheRead, CacheWrite, Reasoning int
}

// Add takes from u whatever it reports. Counts arrive in pieces — Anthropic sends input
// with the first event and output with the last — and later figures replace earlier ones.
func (total *Usage) Add(u Usage) {
	for _, f := range [][2]*int{
		{&total.Input, &u.Input}, {&total.Output, &u.Output}, {&total.CacheRead, &u.CacheRead},
		{&total.CacheWrite, &u.CacheWrite}, {&total.Reasoning, &u.Reasoning},
	} {
		if *f[1] != 0 {
			*f[0] = *f[1]
		}
	}
}

// Error is a failure as an upstream reported it.
type Error struct {
	Type    string
	Code    string
	Message string
}

// Text is everything the error says, for matching against.
func (e *Error) Text() string { return e.Type + " " + e.Code + " " + e.Message }

// title is all there is to say of a web page that came in place of an answer.
var title = regexp.MustCompile(`(?is)<title[^>]*>\s*(.+?)\s*</title>`)

// ParseError reads an error out of whatever an upstream sent: OpenAI's and Anthropic's
// envelopes, Google's, a bare message, or text that is not JSON at all.
func ParseError(body []byte) *Error {
	body = bytes.TrimSpace(body)

	if len(body) > 0 && body[0] == '[' { // Google wraps its error in an array
		var list []jsontext.Value
		if json.Unmarshal(body, &list) == nil && len(list) > 0 {
			body = list[0]
		}
	}

	o, err := shallow.Parse(body)
	if err != nil {
		if page := title.FindSubmatch(body); page != nil {
			return &Error{Message: clip(html.UnescapeString(string(page[1])))}
		}

		return &Error{Message: clip(string(body))}
	}

	e := &Error{Type: o.Text("type"), Code: scalar(o.Get("code")), Message: o.Text("message")}
	if e.Type == "error" {
		e.Type = ""
	}

	for _, key := range []string{"detail", "msg", "error_description"} {
		if e.Message == "" {
			e.Message = o.Text(key)
		}
	}

	if base, err := shallow.Parse(o.Get("base_resp")); err == nil && e.Message == "" { // MiniMax's
		e.Message, e.Code = base.Text("status_msg"), scalar(base.Get("status_code"))
	}

	inner := o.Get("error")
	if inner == nil && o.Has("response") { // response.failed carries it one level down
		if response, err := shallow.Parse(o.Get("response")); err == nil {
			inner = response.Get("error")
		}
	}

	switch inner.Kind() {
	case '"':
		e.Message = o.Text("error")
	case '{':
		in, _ := shallow.Parse(inner)
		e.Message = in.Text("message")
		e.Type = strings.TrimSpace(in.Text("type") + " " + in.Text("status"))
		e.Code = scalar(in.Get("code"))

		if details, err := shallow.Parse(in.Get("details")); err == nil && e.Code == "" {
			e.Code = details.Text("error_code") // Anthropic's place for it
		}
	}

	if e.Message == "" && e.Type == "" && e.Code == "" {
		e.Message = clip(string(body))
	}

	return e
}

// scalar is a string or a number as text: error codes come as either.
func scalar(v jsontext.Value) string {
	switch v.Kind() {
	case '"':
		var s string
		_ = json.Unmarshal(v, &s)

		return s
	case '0':
		return string(v)
	}

	return ""
}

// clip is an error's text short enough to show, and valid UTF-8 even where it was cut.
func clip(s string) string {
	return strings.ToValidUTF8(s[:min(len(s), 500)], "")
}
