package proxy

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/shallow"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// call is one request from a client, from its arrival to the end of its answer.
type call struct {
	s   *Server
	ep  endpoint
	w   http.ResponseWriter
	r   *http.Request
	cfg *config.Config
	key *config.Key

	body       []byte          // as the client sent it
	fields     *shallow.Object // its top level; nil for a multipart form
	boundary   string          // of a multipart form
	stream     bool            // the client asked for a stream
	wantsUsage bool            // and for the usage chunk that closes a chat stream

	began     time.Time
	trace     []Step
	committed bool // the answer has started: it belongs to this client, whatever happens next
	served    route.Leaf
	usage     dialect.Usage
}

// Step is one attempt in a request's trace.
type Step struct {
	Model      string      `json:"model"`
	Credential string      `json:"credential"`
	Upstream   string      `json:"upstream"`
	Class      route.Class `json:"class,omitzero"` // empty for the attempt that answered
	Status     int         `json:"status,omitzero"`
	Ms         int64       `json:"ms"`
	Note       string      `json:"note,omitzero"`
}

func (s *Server) serve(ep endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := &call{s: s, ep: ep, w: w, r: r, cfg: s.Config.Snapshot(), began: time.Now()}

		if c.key = key(r, c.cfg); c.key == nil {
			unauthorized(w, ep)
			return
		}

		name, err := c.read()
		if err != nil {
			refuse(w, ep, http.StatusBadRequest, "invalid_request_error", "", err.Error())
			return
		}

		m := c.cfg.Model(name)
		if m == nil || !c.key.Allows(name) {
			noModel(w, ep, name)
			return
		}

		status := http.StatusOK

		f := s.Router.Walk(r.Context(), c.cfg, m, sync.OnceValue(c.session), c.attempt)
		if f != nil && !c.committed {
			status = c.fail(f)
		}

		c.record(name, status, f)
	}
}

// read takes in the body and returns the model it asks for.
func (c *call) read() (string, error) {
	var err error

	c.body, err = io.ReadAll(http.MaxBytesReader(c.w, c.r.Body, maxBody))
	if err != nil {
		return "", err
	}

	media, params, _ := mime.ParseMediaType(c.r.Header.Get("Content-Type"))
	name := ""

	if media == "multipart/form-data" {
		c.boundary = params["boundary"]
		name = formModel(c.body, c.boundary)
	} else {
		c.fields, err = shallow.Parse(c.body)
		if err != nil {
			return "", errors.New("the body has to be a JSON object")
		}

		c.stream = c.fields.True("stream")
		name = c.fields.Text("model")

		if options, err := shallow.Parse(c.fields.Get("stream_options")); err == nil {
			c.wantsUsage = options.True("include_usage")
		}
	}

	if name == "" {
		return "", errors.New("the request names no model")
	}

	return name, nil
}

// attempt is one try at one target, with its line in the trace.
func (c *call) attempt(ctx context.Context, l route.Leaf) *route.Failure {
	began := time.Now()
	f := c.send(ctx, l)

	step := Step{
		Model:      l.Model.ID,
		Credential: l.Credential.Name,
		Upstream:   l.Target.Model,
		Ms:         time.Since(began).Milliseconds(),
	}

	if f != nil {
		step.Class, step.Status, step.Note = f.Class, f.Status, f.Message
	}

	c.trace = append(c.trace, step)

	return f
}

func (c *call) send(ctx context.Context, l route.Leaf) *route.Failure {
	cr := l.Credential

	if cr.Method != "http" || !slices.Contains(cr.APIs, c.ep.api) {
		return refusal("%s does not serve %s", cr.Name, c.ep.path)
	}

	body, contentType, err := c.outgoing(l)
	if err != nil {
		return refusal("%v", err)
	}

	// A streamed attempt has to say something soon; an answer that comes whole says
	// nothing until it is done.
	patience := l.Policy.Idle
	if c.stream {
		patience = l.Policy.FirstByte
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	quiet := newWatch(patience, cancel)
	defer quiet.timer.Stop()

	res, err := upstream.Post(ctx, cr, c.ep.path, contentType, body, c.r.Header)
	if err != nil {
		return quiet.lost(err)
	}
	defer res.Body.Close()

	if res.StatusCode/100 != 2 {
		said, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))

		return route.Classify(res.StatusCode, res.Header, said, time.Now())
	}

	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))

	switch {
	case media == "text/event-stream" && c.ep.kind == c.ep.api:
		return c.pipeEvents(l, res, quiet)
	case media == "application/json":
		return c.pipeWhole(l, res, quiet)
	}

	return c.pipeBytes(l, res, quiet)
}

// outgoing is the client's body made ready for a target: the model renamed, the extra
// JSON of the credential and then of the target laid over it, everything else as it came.
func (c *call) outgoing(l route.Leaf) (body []byte, contentType string, err error) {
	if c.fields == nil {
		body, err = formWithModel(c.body, c.boundary, l.Target.Model)

		return body, c.r.Header.Get("Content-Type"), err
	}

	o := c.fields.Clone()
	o.SetValue("model", l.Target.Model)

	compat := l.Credential.Compat.Over(l.Target.Compat)
	if c.ep.kind == "chat" && c.stream && !compat.NoStreamUsage {
		o.Merge([]byte(`{"stream_options":{"include_usage":true}}`))
	}

	for _, patch := range []jsontext.Value{l.Credential.Extra[c.ep.kind], l.Target.Extra[c.ep.kind]} {
		if patch != nil {
			o.Merge(patch)
		}
	}

	return o.Bytes(), "application/json", nil
}

// commit starts the answer. From here on no other target can take over.
func (c *call) commit(l route.Leaf, res *http.Response) {
	h := c.w.Header()
	h.Set("Content-Type", res.Header.Get("Content-Type"))
	h.Set("X-Gyrouter-Model", l.Model.ID)
	h.Set("X-Gyrouter-Credential", l.Credential.Name)
	h.Set("X-Gyrouter-Attempts", strconv.Itoa(len(c.trace)+1))

	if c.stream {
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no") // nginx, when one stands in front
	}

	c.w.WriteHeader(res.StatusCode)
	c.committed, c.served = true, l
}

// fail tells the client that no target answered, and returns the status it was told. The
// status follows what kind of failure it was, not the upstream's own status line: an
// upstream's 401 is the router's problem, not a reason for a client to doubt its key.
func (c *call) fail(f *route.Failure) int {
	status, kind := http.StatusBadGateway, "api_error"

	switch f.Class {
	case route.Cancelled:
		return 499

	case route.RateLimit, route.Quota:
		status, kind = http.StatusTooManyRequests, "rate_limit_error"

	case route.Overloaded:
		status, kind = http.StatusServiceUnavailable, "overloaded_error"
		if c.ep.dialect == dialect.Messages {
			status = 529
		}

	case route.Request:
		status, kind = f.Status, cmp.Or(f.Type, "invalid_request_error")
		if status/100 != 4 {
			status = http.StatusBadRequest
		}
	}

	if f.Wait > 0 {
		c.w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(f.Wait.Seconds()))))
	}

	message := cmp.Or(f.Message, fmt.Sprintf("the upstream answered %d", f.Status))
	refuse(c.w, c.ep, status, kind, f.Code, message)

	return status
}

func (c *call) record(model string, status int, f *route.Failure) {
	attrs := []any{
		"path", c.ep.path, "model", model, "key", c.key.Name, "status", status,
		"attempts", len(c.trace), "ms", time.Since(c.began).Milliseconds(),
	}

	if f != nil {
		attrs = append(attrs, "error", f.Class, "said", f.Message)
	}

	if c.committed {
		attrs = append(attrs, "served", c.served.Model.ID, "credential", c.served.Credential.Name,
			"in", c.usage.Input, "out", c.usage.Output, "cached", c.usage.CacheRead)
	}

	c.s.Log.Info("request", attrs...)
}

func refusal(format string, args ...any) *route.Failure {
	return &route.Failure{
		Class:  route.Request,
		Status: http.StatusBadRequest,
		Error:  dialect.Error{Type: "invalid_request_error", Message: fmt.Sprintf(format, args...)},
	}
}
