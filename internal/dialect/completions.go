package dialect

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/shallow"
)

// completionsCodec is the legacy completions API as a client speaks it: a prompt in, text
// out. An endpoint that has the real thing is piped; any other is asked as chat, with the
// prompt as the one thing the user said.
type completionsCodec struct{ chatCodec }

type completion struct {
	ID      string             `json:"id"`
	Object  string             `json:"object"`
	Created int64              `json:"created"`
	Model   string             `json:"model"`
	Choices []completionChoice `json:"choices"`
	Usage   *chatCounts        `json:"usage,omitzero"`
}

type completionChoice struct {
	Text         string         `json:"text"`
	Index        int            `json:"index"`
	Logprobs     jsontext.Value `json:"logprobs"`
	FinishReason *string        `json:"finish_reason"`
}

func (completionsCodec) Parse(body []byte) (*Request, error) {
	o, err := shallow.Parse(body)
	if err != nil {
		return nil, errors.New("the body has to be a JSON object")
	}

	// Both change what the text means, and chat can do neither.
	if o.Text("suffix") != "" || o.True("echo") {
		return nil, errors.New("this model's upstream completes a prompt, without suffix or echo")
	}

	r := &Request{From: Completions}

	var (
		prompt, stop jsontext.Value
		one          string
		many         []string
		options      streamOptions
	)

	take(o, "prompt", &prompt)

	switch {
	case json.Unmarshal(prompt, &one) == nil:
	case json.Unmarshal(prompt, &many) == nil && len(many) == 1:
		one = many[0]
	default:
		return nil, errors.New("prompt has to be one piece of text")
	}

	r.Messages = []Message{{Role: "user", Blocks: []Block{text(one)}}}

	take(o, "model", &r.Model)
	take(o, "max_tokens", &r.MaxTokens)
	take(o, "temperature", &r.Temperature)
	take(o, "top_p", &r.TopP)
	take(o, "stream", &r.Stream)
	take(o, "user", &r.User)

	if take(o, "stream_options", &options) {
		r.WantsUsage = options.IncludeUsage
	}

	if take(o, "stop", &stop) {
		r.Stop = oneOrMany(stop)
	}

	r.Effort = effort.Read(o)
	r.Extra = o

	return r, nil
}

type completionsWriter struct {
	chunk      completion // the envelope every piece shares
	wantsUsage bool
	usage      Usage
}

func (completionsCodec) Writer(r *Request) Writer {
	return &completionsWriter{
		chunk: completion{
			ID: newID("cmpl-"), Object: "text_completion", Created: now().Unix(), Model: r.Model,
		},
		wantsUsage: r.WantsUsage,
	}
}

func (w *completionsWriter) piece(said string, finish *string) []byte {
	c := w.chunk
	c.Choices = []completionChoice{{
		Text: said, Logprobs: jsontext.Value("null"), FinishReason: finish,
	}}

	return sse("", raw(c))
}

func (w *completionsWriter) Write(e Event) []byte {
	switch e.Kind {
	case "text":
		return w.piece(e.Text, nil)

	case "stop":
		finish := chatFinish[e.Stop]

		return w.piece("", &finish)

	case "usage":
		w.usage.Add(*e.Usage)

	case "error":
		return StreamError(Chat, *e.Err)
	}

	return nil
}

func (w *completionsWriter) Close() []byte {
	var out []byte

	if w.wantsUsage {
		c := w.chunk
		c.Choices, c.Usage = []completionChoice{}, chatCountsOf(w.usage)
		out = sse("", raw(c))
	}

	return append(out, sse("", []byte("[DONE]"))...)
}

func (completionsCodec) Encode(r *Request, events []Event) []byte {
	answer := completion{
		ID: newID("cmpl-"), Object: "text_completion", Created: now().Unix(), Model: r.Model,
	}

	var (
		said   strings.Builder
		usage  Usage
		finish = "stop"
	)

	for _, e := range events {
		switch e.Kind {
		case "text":
			said.WriteString(e.Text)
		case "stop":
			finish = chatFinish[e.Stop]
		case "usage":
			usage.Add(*e.Usage)
		}
	}

	answer.Choices = []completionChoice{{
		Text: said.String(), Logprobs: jsontext.Value("null"), FinishReason: &finish,
	}}
	answer.Usage = chatCountsOf(usage)

	return raw(answer)
}
