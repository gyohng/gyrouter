package dialect

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/gyohng/gyrouter/internal/shallow"
)

// Glance is what the pipe has to know about a stream event it passes on without decoding.
type Glance struct {
	Output bool   // carries text, thinking or a tool call; only looked for before the commit
	End    bool   // closes the response
	Bare   bool   // chat: nothing but usage — a client that did not ask for usage must not see it
	Usage  *Usage // token counts, when the event has them
	Err    *Error // the upstream reports a failure
	ID     string // responses: the response's own id, from its closing event or whole body
}

// Look reads from an event only what forwarding it takes. Most events of a committed
// stream are recognised by name or by a substring and never parsed.
func Look(dialect string, f Frame, committed bool) Glance {
	if f.Data == nil {
		return Glance{} // a comment, there to keep the connection open
	}

	switch dialect {
	case Messages:
		return lookMessages(f)
	case Responses:
		return lookResponses(f)
	}

	return lookChat(f, committed)
}

func lookChat(f Frame, committed bool) Glance {
	if bytes.Equal(f.Data, []byte("[DONE]")) {
		return Glance{End: true}
	}

	// Once committed, a chunk that only carries text needs no reading at all.
	if committed && !has(f.Data, `"usage"`) && !has(f.Data, `"finish_reason"`) &&
		!has(f.Data, `"error"`) {
		return Glance{}
	}

	var chunk struct {
		Choices []struct {
			Delta        jsontext.Value `json:"delta"`
			Text         string         `json:"text"` // legacy completions
			FinishReason *string        `json:"finish_reason"`
			Usage        *chatUsage     `json:"usage"` // where Moonshot puts it
		} `json:"choices"`
		Usage *chatUsage     `json:"usage"`
		Error jsontext.Value `json:"error"`
	}

	if err := json.Unmarshal(f.Data, &chunk); err != nil {
		return Glance{Output: true} // not ours to understand; let it through
	}

	var g Glance

	if chunk.Error.Kind() == '{' || chunk.Error.Kind() == '"' {
		g.Err = ParseError(f.Data)
	}

	if chunk.Usage != nil {
		g.Usage = chunk.Usage.usage()
		g.Bare = len(chunk.Choices) == 0
	}

	for _, c := range chunk.Choices {
		if c.Usage != nil {
			g.Usage = c.Usage.usage()
		}

		g.End = g.End || c.FinishReason != nil
		g.Output = g.Output || c.FinishReason != nil || c.Text != "" || says(c.Delta)
	}

	return g
}

// has reports whether data holds the key with a value other than null. A quote inside a
// JSON string is escaped, so the key cannot be mistaken for text the model wrote.
func has(data []byte, key string) bool {
	for {
		_, after, found := bytes.Cut(data, []byte(key))
		if !found {
			return false
		}

		data = bytes.TrimLeft(after, " :")
		if !bytes.HasPrefix(data, []byte("null")) {
			return true
		}
	}
}

// says reports whether a chat delta holds anything beyond its role: content, reasoning
// under whichever name the vendor gave it, a tool call.
func says(delta jsontext.Value) bool {
	o, err := shallow.Parse(delta)
	if err != nil {
		return false
	}

	for _, key := range o.Keys() {
		switch string(o.Get(key)) {
		case `null`, `""`, `[]`, `{}`:
		default:
			if key != "role" {
				return true
			}
		}
	}

	return false
}

func lookMessages(f Frame) Glance {
	name := f.Name
	if name == "" {
		name = typeOf(f.Data)
	}

	switch name {
	case "ping":
		return Glance{}
	case "error":
		return Glance{Err: ParseError(f.Data)}
	case "message_stop":
		return Glance{Output: true, End: true}
	case "message_start", "message_delta":
		var ev struct {
			Usage   *messagesUsage `json:"usage"`
			Message struct {
				Usage *messagesUsage `json:"usage"`
			} `json:"message"`
		}
		_ = json.Unmarshal(f.Data, &ev)

		g := Glance{Output: name == "message_delta"}
		if u := cmp.Or(ev.Usage, ev.Message.Usage); u != nil {
			g.Usage = u.usage()
		}

		return g
	}

	return Glance{Output: true}
}

func lookResponses(f Frame) Glance {
	name := f.Name
	if name == "" {
		name = typeOf(f.Data)
	}

	switch name {
	case "response.created", "response.in_progress", "response.queued":
		return Glance{}
	case "error":
		return Glance{Err: ParseError(f.Data)}
	case "response.completed", "response.incomplete", "response.failed":
		var ev struct {
			Response struct {
				ID    string          `json:"id"`
				Usage *responsesUsage `json:"usage"`
			} `json:"response"`
		}
		_ = json.Unmarshal(f.Data, &ev)

		g := Glance{Output: true, End: true, ID: ev.Response.ID}
		if ev.Response.Usage != nil {
			g.Usage = ev.Response.Usage.usage()
		}

		if name == "response.failed" {
			g.Err = ParseError(f.Data)
		}

		return g
	}

	return Glance{Output: true}
}

// LookBody reads a whole, non-streamed answer: its token counts, and whether it is an
// error that came with a status of 200.
func LookBody(dialect string, body []byte) Glance {
	var answer struct {
		ID    string         `json:"id"`
		Usage jsontext.Value `json:"usage"`
		Error jsontext.Value `json:"error"`
	}

	if json.Unmarshal(body, &answer) != nil {
		return Glance{}
	}

	var g Glance

	if answer.Error.Kind() == '{' || answer.Error.Kind() == '"' {
		g.Err = ParseError(body)
	}

	var u interface{ usage() *Usage }

	switch dialect {
	case Messages:
		u = new(messagesUsage)
	case Responses:
		u = new(responsesUsage)
		g.ID = answer.ID
	default:
		u = new(chatUsage)

		// Images and transcriptions count in the names of Responses.
		if o, err := shallow.Parse(answer.Usage); err == nil && o.Has("input_tokens") {
			u = new(responsesUsage)
		}
	}

	if answer.Usage.Kind() == '{' && json.Unmarshal(answer.Usage, u) == nil {
		g.Usage = u.usage()
	}

	return g
}

func typeOf(data []byte) string {
	var ev struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(data, &ev)

	return ev.Type
}

// chat and responses count cached tokens inside the input; messages reports them apart.

type chatUsage struct {
	Prompt        int `json:"prompt_tokens"`
	Completion    int `json:"completion_tokens"`
	CacheHit      int `json:"prompt_cache_hit_tokens"` // DeepSeek
	Cached        int `json:"cached_tokens"`
	PromptDetails struct {
		Cached     int `json:"cached_tokens"`
		CacheWrite int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails struct {
		Reasoning int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u *chatUsage) usage() *Usage {
	read := max(u.PromptDetails.Cached, u.CacheHit, u.Cached)
	write := u.PromptDetails.CacheWrite

	return &Usage{
		Input:      max(u.Prompt-read-write, 0),
		Output:     u.Completion,
		CacheRead:  read,
		CacheWrite: write,
		Reasoning:  u.CompletionDetails.Reasoning,
	}
}

type responsesUsage struct {
	Input        int `json:"input_tokens"`
	Output       int `json:"output_tokens"`
	InputDetails struct {
		Cached     int `json:"cached_tokens"`
		CacheWrite int `json:"cache_write_tokens"`
	} `json:"input_tokens_details"`
	OutputDetails struct {
		Reasoning int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

func (u *responsesUsage) usage() *Usage {
	read, write := u.InputDetails.Cached, u.InputDetails.CacheWrite

	return &Usage{
		Input:      max(u.Input-read-write, 0),
		Output:     u.Output,
		CacheRead:  read,
		CacheWrite: write,
		Reasoning:  u.OutputDetails.Reasoning,
	}
}

type messagesUsage struct {
	Input         int `json:"input_tokens"`
	Output        int `json:"output_tokens"`
	CacheRead     int `json:"cache_read_input_tokens"`
	CacheWrite    int `json:"cache_creation_input_tokens"`
	OutputDetails struct {
		Thinking int `json:"thinking_tokens"`
	} `json:"output_tokens_details"`
}

func (u *messagesUsage) usage() *Usage {
	return &Usage{
		Input:      u.Input,
		Output:     u.Output,
		CacheRead:  u.CacheRead,
		CacheWrite: u.CacheWrite,
		Reasoning:  u.OutputDetails.Thinking,
	}
}
