package proxy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/store"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// asked puts the request to a credential that is a process: a vendor's CLI, an agent, a
// script. A process speaks no dialect; its answer arrives as events and goes to the client
// the way a translated one does.
func (c *call) asked(ctx context.Context, l route.Leaf, step *Step) *route.Failure {
	cr := l.Credential

	switch {
	case c.ep.kind == "count_tokens":
		return c.estimate(l)
	case c.ep.kind != c.ep.api:
		return refusal("%s does not serve %s", cr.Name, c.ep.path)
	}

	req, err := c.request()
	if err != nil {
		return refusal("%v", err)
	}

	if len(req.Messages) == 0 {
		return refusal("the request has no messages")
	}

	step.Via, step.Note = cr.Method, strings.Join(req.Notes, "; ")

	efforts := l.Model.Efforts
	if l.Target.Efforts != nil {
		efforts = l.Target.Efforts
	}

	// A CLI names its levels; with none set for the model, those are the ones to pick from.
	if efforts == nil {
		efforts = map[string]string{}
		for _, level := range upstream.Levels(cr) {
			efforts[level] = level
		}
	}

	ask := upstream.Ask{
		Request: req, Model: l.Target.Model, Effort: req.Effort.For(efforts).Literal,
		Told: io.Discard, Heard: io.Discard,
	}

	// As over HTTP: a streamed attempt has to say something soon.
	patience := l.Policy.Idle
	if c.stream {
		patience = l.Policy.FirstByte
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	quiet := newWatch(patience, cancel)
	defer quiet.timer.Stop()

	var told bytes.Buffer

	if c.kept != nil {
		c.received = store.Clip{}
		ask.Told, ask.Heard = &told, &c.received
	}

	// What a process reports as wrong is an error inside an answer, and is read like one.
	t := &relay{c: c, l: l, req: req, client: dialect.For(c.ep.api)}
	t.res = &http.Response{StatusCode: http.StatusOK}

	if req.Stream {
		t.writer = t.client.Writer(req)
	}

	var (
		flush  = http.NewResponseController(c.w)
		failed *route.Failure
	)

	err = c.s.Local.Run(ctx, cr, ask, func(e dialect.Event) {
		if failed != nil {
			return
		}

		quiet.timer.Reset(time.Duration(l.Policy.Idle))

		var said []byte
		if e.Kind == "error" {
			said = []byte(e.Err.Text())
		}

		if failed = t.take([]dialect.Event{e}, said); failed != nil {
			cancel()
			return
		}

		if c.committed {
			flush.Flush()
		}
	})

	if c.kept != nil {
		c.kept.Sent = told.Bytes()
	}

	var unfit upstream.Unfit

	switch {
	case failed != nil:
		return failed
	case err == nil:
		return t.finish()
	case errors.As(err, &unfit):
		return refusal("%v", err)
	case ctx.Err() != nil:
		failed = quiet.lost(err)
	default:
		failed = route.Classify(http.StatusOK, nil, []byte(err.Error()), time.Now())
	}

	if c.committed {
		failed.Final = true
		c.w.Write(dialect.StreamError(c.ep.dialect, failed.Error))
	}

	return failed
}
