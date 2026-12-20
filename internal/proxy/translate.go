package proxy

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/shallow"
)

var paths = map[string]string{
	dialect.Chat: "/chat/completions", dialect.Responses: "/responses", dialect.Messages: "/messages",
}

// translated is the request rendered in a dialect the credential speaks: the client's own
// if it has it and is only kept off the pipe, else the first it lists.
func (c *call) translated(l route.Leaf, compat config.Compat) (outgoing, error) {
	cr := l.Credential
	to := c.ep.api

	if to == dialect.Completions || !slices.Contains(cr.APIs, to) {
		i := slices.IndexFunc(cr.APIs, func(api string) bool { return api != dialect.Completions })
		if i < 0 {
			return outgoing{}, fmt.Errorf("%s does not serve %s", cr.Name, c.ep.path)
		}

		to = cr.APIs[i]
	}

	req, err := c.request()
	if err != nil {
		return outgoing{}, err
	}

	body, err := dialect.For(to).Render(req, dialect.Options{
		Model: l.Target.Model, Compat: compat, MaxOutput: l.Model.Meta.MaxOutput, Session: c.session(),
	})
	if err != nil {
		return outgoing{}, err
	}

	if cr.Extra[to] != nil || l.Target.Extra[to] != nil {
		o, _ := shallow.Parse(body)
		extra(o, l, to)
		body = o.Bytes()
	}

	out := outgoing{path: paths[to], contentType: "application/json", body: body}
	out.via, out.request = to, req

	if to == c.ep.api {
		out.header = c.r.Header
	}

	return out, nil
}

// estimate answers a token count for a model whose upstream cannot be asked for one.
func (c *call) estimate(l route.Leaf) *route.Failure {
	req, err := c.request()
	if err != nil {
		return refusal("%v", err)
	}

	c.commit(l, http.StatusOK, "application/json")
	fmt.Fprintf(c.w, `{"input_tokens":%d}`, req.Tokens())

	return nil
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
			return quiet.lost(err)
		}

		if g := dialect.LookBody(out.via, body); g.Err != nil {
			return route.Classify(res.StatusCode, res.Header, body, time.Now())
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
			return c.cutOff(err, false, quiet)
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
		case "usage":
			c.usage.Add(*e.Usage)

		case "stop":
			t.ended = true

		case "error":
			f := route.Classify(t.res.StatusCode, t.res.Header, said, time.Now())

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
