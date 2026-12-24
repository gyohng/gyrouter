package proxy

import (
	"context"
	"encoding/json/jsontext"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/route"
)

// watch cancels an attempt whose upstream has gone silent.
type watch struct {
	timer  *time.Timer
	silent atomic.Bool
}

func newWatch(patience config.Duration, cancel func()) *watch {
	w := &watch{}
	w.timer = time.AfterFunc(time.Duration(patience), func() {
		w.silent.Store(true)
		cancel()
	})

	return w
}

// cutShort says that an answer broke off, however the connection ended.
const cutShort = "the upstream's answer stopped short"

// lost is the failure of an attempt whose connection gave out.
func (w *watch) lost(message string) *route.Failure {
	if w.silent.Load() {
		message = "the upstream went silent"
	}

	return &route.Failure{
		Class:  route.Network,
		Silent: w.silent.Load(),
		Error:  dialect.Error{Type: "api_error", Message: message},
	}
}

// pipeEvents carries a stream to the client event by event, in the upstream's own bytes.
// The opening events are held until one carries output: an upstream may answer 200, open
// the stream and only then say that it is overloaded, and until something has been written
// to the client another target can still take the request.
func (c *call) pipeEvents(l route.Leaf, res *http.Response, quiet *watch) *route.Failure {
	scan := dialect.NewScanner(res.Body)
	out := http.NewResponseController(c.w)

	var (
		held   []byte
		ended  bool
		failed *route.Failure // reported by the upstream once the answer was the client's
	)

	for {
		frame, err := scan.Next()
		if err != nil && failed != nil {
			return failed // the stream said why it ended
		}

		if err != nil {
			return c.cutOff(ended, quiet)
		}

		quiet.timer.Reset(time.Duration(l.Policy.Idle))

		g := dialect.Look(c.ep.dialect, frame, c.committed)
		ended = ended || g.End

		if g.ID != "" {
			c.made(l, g.ID)
		}

		if g.Usage != nil {
			c.usage.Add(*g.Usage)
		}

		// The usage chunk gyrouter asked for, and the client did not.
		if g.Bare && !c.wantsUsage {
			continue
		}

		if !c.committed {
			if g.Err != nil {
				return route.Classify(res.StatusCode, res.Header, frame.Data, time.Now())
			}

			if !g.Output && !g.End {
				held = append(held, frame.Raw...)
				continue
			}

			c.commit(l, res.StatusCode, res.Header.Get("Content-Type"))
			c.w.Write(held)
		} else if g.Err != nil && failed == nil {
			failed = route.Classify(http.StatusOK, res.Header, frame.Data, time.Now())
			failed.Final = true
		}

		c.w.Write(frame.Raw)

		if !scan.Buffered() {
			out.Flush()
		}
	}
}

// cutOff ends a stream that has no more events. One that stopped before its closing event
// is an error and the client is told so: a tool call cut short must not look complete.
func (c *call) cutOff(ended bool, quiet *watch) *route.Failure {
	if ended {
		return nil
	}

	f := quiet.lost(cutShort)
	if context.Cause(c.r.Context()) == errStopped {
		f.Message = errStopped.Error()
	}

	if c.committed {
		f.Final = true
		c.w.Write(dialect.StreamError(c.ep.dialect, f.Error))
	}

	return f
}

// pipeWhole carries an answer that came in one piece.
func (c *call) pipeWhole(l route.Leaf, res *http.Response, quiet *watch) *route.Failure {
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return quiet.lost(cutShort)
	}

	if !jsontext.Value(body).IsValid() {
		e := dialect.Error{Type: "api_error", Message: "the upstream's answer is not JSON"}
		return &route.Failure{Class: route.Server, Error: e}
	}

	g := dialect.LookBody(c.ep.dialect, body)
	if g.Err != nil {
		return route.Classify(res.StatusCode, res.Header, body, time.Now())
	}

	if f := unanswered(c.ep.kind, res, body); f != nil {
		return f
	}

	if g.Usage != nil {
		c.usage.Add(*g.Usage)
	}

	if g.ID != "" {
		c.made(l, g.ID)
	}

	c.commit(l, res.StatusCode, res.Header.Get("Content-Type"))
	c.w.Write(body)

	return nil
}

// pipeForwarded carries the stream of an endpoint that is only forwarded, images or
// transcriptions, reading no more of it than the usage its last event reports.
func (c *call) pipeForwarded(l route.Leaf, res *http.Response, quiet *watch) *route.Failure {
	c.commit(l, res.StatusCode, res.Header.Get("Content-Type"))

	scan := dialect.NewScanner(res.Body)
	out := http.NewResponseController(c.w)

	for {
		frame, err := scan.Next()
		if err == io.EOF {
			return nil
		}

		if err != nil {
			f := quiet.lost(cutShort)
			f.Final = true

			return f
		}

		quiet.timer.Reset(time.Duration(l.Policy.Idle))
		c.w.Write(frame.Raw)
		out.Flush()

		if g := dialect.LookBody(c.ep.dialect, frame.Data); g.Usage != nil {
			c.usage.Add(*g.Usage)
		}
	}
}

// pipeBytes carries an answer gyrouter does not read, as audio.
func (c *call) pipeBytes(l route.Leaf, res *http.Response, quiet *watch) *route.Failure {
	c.commit(l, res.StatusCode, res.Header.Get("Content-Type"))

	out := http.NewResponseController(c.w)
	buf := make([]byte, 32<<10)

	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			quiet.timer.Reset(time.Duration(l.Policy.Idle))
			c.w.Write(buf[:n])
			out.Flush()
		}

		if err == io.EOF {
			return nil
		}

		if err != nil {
			f := quiet.lost(cutShort)
			f.Final = true

			return f
		}
	}
}
