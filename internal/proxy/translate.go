package proxy

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/shallow"
)

var paths = map[string]string{
	dialect.Chat: "/chat/completions", dialect.Responses: "/responses", dialect.Messages: "/messages",
}

// translated is the request rendered in a dialect the credential speaks, and fitted to
// what the target takes.
func (c *call) translated(l route.Leaf, t terms) (outgoing, error) {
	req, err := c.request()
	if err != nil {
		return outgoing{}, err
	}

	if t.know.NoThinking {
		req = req.WithoutThinking()
	}

	if _, worded := c.untaken(l.Model.Meta.Input); worded {
		req = req.Worded()
	}

	body, err := dialect.For(t.to).Render(req, dialect.Options{
		Model: l.Target.Model, Compat: t.compat, MaxOutput: l.Model.Meta.MaxOutput, Session: c.session(),
		Links: isGemini(l) || strings.Contains(l.Credential.BaseURL, "openrouter.ai"),
	})
	if err != nil {
		return outgoing{}, err
	}

	// Anthropic takes thinking only from a model that thought before its last tool call,
	// and one that was asked elsewhere did not, as far as Anthropic can tell.
	o, _ := shallow.Parse(body)
	moved := t.fit(o, l, req.Effort, effort.Target{
		Translated: req.From != t.to, Mute: t.to == dialect.Messages && req.Unthought(),
	})

	out := outgoing{path: paths[t.to], contentType: "application/json", body: o.Bytes(), fields: o}
	out.via, out.request, out.moved = t.to, req, moved

	if t.to == c.ep.api {
		out.header = c.r.Header
	}

	return out, nil
}

// estimated answers a token count that no upstream gave, and reports whether it was one.
func (c *call) estimated() bool {
	if c.ep.kind != "count_tokens" {
		return false
	}

	req, err := c.request()
	if err != nil {
		return false
	}

	c.w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(c.w, `{"input_tokens":%d}`, req.Tokens())

	return true
}

// relay is an answer on its way from an upstream of one dialect to a client of another.
type relay struct {
	c   *call
	l   route.Leaf
	res *http.Response
	req *dialect.Request

	client dialect.Codec
	writer dialect.Writer  // nil for a client that takes its answer whole
	events []dialect.Event // gathered for such a client
	held   []byte          // written for a stream that has not committed yet
	ended  bool
}

// relay carries an answer across dialects: read into events, written in the client's
// terms. Whether the upstream streamed and whether the client wants a stream are apart —
// either can be had from the other. As on the pipe, nothing reaches the client before an
// event carries output.
func (c *call) relay(
	l route.Leaf, res *http.Response, quiet *watch, out outgoing, streamed bool,
) *route.Failure {
	t := &relay{c: c, l: l, res: res, req: out.request, client: dialect.For(c.ep.api)}
	if t.req.Stream {
		t.writer = t.client.Writer(t.req)
	}

	upstream := dialect.For(out.via)

	if !streamed {
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return quiet.lost(cutShort)
		}

		if g := dialect.LookBody(out.via, body); g.Err != nil {
			return route.Classify(res.StatusCode, res.Header, body, time.Now())
		}

		if f := unanswered(out.via, res, body); f != nil {
			return f
		}

		events, err := upstream.Decode(body)
		if err != nil {
			return &route.Failure{
				Class: route.Server, Error: dialect.Error{Type: "api_error", Message: err.Error()},
			}
		}

		if f := t.take(events, body); f != nil {
			return f
		}

		return t.finish()
	}

	scan := dialect.NewScanner(res.Body)
	rd := upstream.Reader()
	flush := http.NewResponseController(c.w)

	for {
		frame, err := scan.Next()
		if err != nil && t.ended {
			return t.finish()
		}

		if err != nil {
			return c.cutOff(false, quiet)
		}

		quiet.timer.Reset(time.Duration(l.Policy.Idle))

		if f := t.take(rd.Read(frame), frame.Data); f != nil {
			return f
		}

		if c.committed && !scan.Buffered() {
			flush.Flush()
		}
	}
}

// take passes on the events of one frame, or of a whole answer. said is what the upstream
// sent for them, which a failure is classified by.
func (t *relay) take(events []dialect.Event, said []byte) *route.Failure {
	c := t.c

	for _, e := range events {
		switch e.Kind {
		case "call":
			t.req.Mend(e.Call)

		case "usage":
			c.usage.Add(*e.Usage)

		case "stop":
			t.ended = true

		case "error":
			f := route.Classify(t.res.StatusCode, t.res.Header, said, time.Now())
			f.Error = *e.Err

			if c.committed {
				f.Final = true
				c.w.Write(t.writer.Write(e))
			}

			return f
		}

		if t.writer == nil {
			t.events = append(t.events, e)
			continue
		}

		out := t.writer.Write(e)

		if !c.committed {
			if e.Kind == "start" || e.Kind == "usage" {
				t.held = append(t.held, out...)
				continue
			}

			c.commit(t.l, http.StatusOK, "text/event-stream")
			c.w.Write(t.held)
		}

		c.w.Write(out)
	}

	return nil
}

// finish closes an answer that arrived complete.
func (t *relay) finish() *route.Failure {
	if t.writer != nil {
		t.c.w.Write(t.writer.Close())
		return nil
	}

	t.c.commit(t.l, http.StatusOK, "application/json")
	t.c.w.Write(t.client.Encode(t.req, t.events))

	return nil
}
