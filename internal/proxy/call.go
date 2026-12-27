package proxy

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/quirk"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/shallow"
	"github.com/gyohng/gyrouter/internal/store"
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

	model      string          // the id of the model it asks for
	body       []byte          // as the client sent it
	fields     *shallow.Object // its top level; nil for a multipart form
	boundary   string          // of a multipart form
	stream     bool            // the client asked for a stream
	wantsUsage bool            // and for the usage chunk that closes a chat stream
	level      string          // the effort the model's name carried, as in glm-5(high)
	isTest     bool            // it asks even what is cooling down
	running    int64           // its id among what is running; 0 for a probe

	session func() string                    // the conversation it belongs to, found once
	request func() (*dialect.Request, error) // the body in no dialect's terms, read once

	began     time.Time
	first     time.Time // when the answer started
	trace     []Step
	last      string     // the target asked last
	targets   int        // how many were asked, each once however often it was retried
	leaf      route.Leaf // the target being asked, as the router books it
	failed    route.Leaf // the target whose failure the client is told of, if nobody answers
	refused   bool       // that one refused the request itself
	committed bool       // the answer has started: it belongs to this client, whatever happens next
	served    route.Leaf
	usage     dialect.Usage

	kept     *store.Bodies // the payloads, for the log; nil when it keeps none
	received store.Clip    // what the last attempt's upstream answered
	response store.Clip    // what the client was sent
}

// tap copies what a client is sent into the log.
type tap struct {
	http.ResponseWriter
	kept *store.Clip
}

func (t tap) Write(p []byte) (int, error) {
	t.kept.Write(p)

	return t.ResponseWriter.Write(p)
}

func (t tap) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// keep has the log hold the payloads of a request that was read, whatever becomes of it.
func (c *call) keep() {
	if !c.cfg.Settings.Log.Bodies {
		return
	}

	c.kept = &store.Bodies{Request: c.body}
	c.w = tap{c.w, &c.response}

	if c.fields == nil {
		c.kept.Request = note(c.r.Header.Get("Content-Type"))
	}
}

// textual reports whether a body of this type is one to keep in the log as it is.
func textual(contentType string) bool {
	media, _, _ := mime.ParseMediaType(contentType)

	return media == "application/json" || strings.HasPrefix(media, "text/")
}

// note stands in the log for a body that is not text.
func note(contentType string) []byte {
	media, _, _ := mime.ParseMediaType(contentType)

	return []byte("<" + media + ">")
}

// Step is one attempt in a request's trace.
type Step struct {
	Model      string      `json:"model"`
	ID         string      `json:"id,omitzero"` // of the credential, which may be renamed
	Credential string      `json:"credential"`
	Upstream   string      `json:"upstream"`
	Via        string      `json:"via,omitzero"` // the dialect it was translated into
	Learned    []string    `json:"learned,omitempty"`
	Skipped    bool        `json:"skipped,omitzero"` // it was cooling down or busy, and not asked
	Class      route.Class `json:"class,omitzero"`   // empty for the attempt that answered
	Status     int         `json:"status,omitzero"`
	Wait       string      `json:"wait,omitzero"` // when the upstream said to come back
	Ms         int64       `json:"ms"`
	Note       string      `json:"note,omitzero"`
}

func (s *Server) serve(ep endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := s.Config.Snapshot()

		k := key(r, cfg)
		if k == nil {
			if off := cfg.Key(secret(r)); off != nil {
				s.turnedOff(ep, w, r, off)
			} else {
				unauthorized(w, r, ep, cfg)
			}

			return
		}

		s.answer(ep, w, r, k)
	}
}

// turnedOff refuses a request for its key, and logs it: the holder may come to ask about it.
func (s *Server) turnedOff(ep endpoint, w http.ResponseWriter, r *http.Request, k *config.Key) {
	c := &call{s: s, ep: ep, w: w, r: r, cfg: s.Config.Snapshot(), key: k, began: time.Now()}

	name, err := c.read()
	if err == nil {
		c.keep()
	}

	unauthorized(c.w, r, ep, c.cfg)

	if err != nil {
		return
	}

	base, _ := effort.Named(name)
	if m := cmp.Or(c.cfg.Model(name), c.cfg.Model(base)); m != nil {
		base = m.ID
	}

	c.record(cut(base), http.StatusUnauthorized, &route.Failure{
		Class: route.Auth, Error: dialect.Error{Code: "key_off", Message: keyOff},
	})
}

// Chat answers the admin's own chat page: a Responses request that needs no API key.
func (s *Server) Chat(w http.ResponseWriter, r *http.Request) {
	isResponses := func(e endpoint) bool { return e.kind == "responses" }

	s.answer(endpoints[slices.IndexFunc(endpoints, isResponses)], w, r, admin)
}

// answer serves a request to whoever holds the key.
func (s *Server) answer(ep endpoint, w http.ResponseWriter, r *http.Request, k *config.Key) {
	c := &call{s: s, ep: ep, w: w, r: r, cfg: s.Config.Snapshot(), key: k, began: time.Now()}

	name, err := c.read()

	if _, isLarge := errors.AsType[*http.MaxBytesError](err); isLarge {
		message := fmt.Sprintf("the request is larger than the %d MB gyrouter takes", maxBody>>20)
		refuse(w, ep, http.StatusRequestEntityTooLarge, "request_too_large", "", message)
		return
	}

	if err != nil {
		refuse(w, ep, http.StatusBadRequest, "invalid_request_error", "", err.Error())
		return
	}

	c.keep()

	m := c.cfg.Model(name)
	if base, level := effort.Named(name); m == nil && c.cfg.Model(base) != nil {
		c.level, m = level, c.cfg.Model(base)
	}

	if m == nil || !c.key.Allows(m.ID) {
		c.missing(name, m)
		return
	}

	// Counting tokens spends none.
	if ep.kind != "count_tokens" {
		if f := s.over(k, c.began); f != nil {
			c.record(m.ID, c.fail(f), f)
			return
		}
	}

	c.run(m)
}

// missing refuses a request for a model that is not there, or for m, which its key may not use.
// Which of the two is for the log alone: the client hears of the name just as it asked for it.
func (c *call) missing(name string, m *config.Model) {
	name = cut(name)

	f := noModel(c.cfg, c.key, name)
	status := c.fail(f)

	// Logged without its level, as the name to give a model.
	name, _ = effort.Named(name)

	if m != nil {
		name = m.ID
		f.Code, f.Message = "model_denied", "this key may not use "+name
	}

	c.record(name, status, f)
}

// cut is a name as much of it as is worth logging: it can be anything a client sent.
func cut(name string) string {
	if len(name) <= 200 {
		return name
	}

	return strings.ToValidUTF8(name[:200], "") + "…"
}

// run walks the model's targets with the request, and logs how it went.
func (c *call) run(m *config.Model) {
	c.model = m.ID

	ctx, stop := context.WithCancelCause(c.r.Context())
	defer stop(nil)
	c.r = c.r.WithContext(ctx)

	c.running = c.s.begin(Running{
		TS: c.began.UnixMilli(), Key: c.key.ID, Model: m.ID, API: c.ep.kind, Stream: c.stream,
		Session: c.r.Header.Get("x-session-id"),
	}, func() { stop(errStopped) })
	defer c.s.end(c.running)

	// With its key, this finds the request in the log.
	c.w.Header().Set("X-Gyrouter-Began", strconv.FormatInt(c.began.UnixMilli(), 10))

	c.prepare()

	status := http.StatusOK

	walk := c.s.Router.Walk
	if c.isTest {
		walk = c.s.Router.Insist
	}

	f := walk(c.r.Context(), c.cfg, m, c.session, c.attempt, c.pass)
	if f != nil && f.Class != route.Cancelled && c.estimated() {
		f = nil
	}

	if f != nil && !c.committed {
		status = c.fail(f)
	}

	c.record(m.ID, status, f)

	// Speech or a picture has no way to say that it is not whole, but for a broken connection.
	if f != nil && c.committed && c.ep.kind != c.ep.api {
		panic(http.ErrAbortHandler)
	}
}

// prepare readies what attempts read of the request, each worked out once when first asked.
func (c *call) prepare() {
	c.session = sync.OnceValue(c.conversation)
	c.request = sync.OnceValues(func() (*dialect.Request, error) {
		req, err := dialect.For(c.ep.api).Parse(c.body)
		if err == nil {
			req.Effort = c.intent(req.Effort)
		}

		return req, err
	})
}

// Probe sends a cooled target a prompt of its own, a few tokens long, to learn whether it is
// back. Only text and embeddings have one; another kind is refused as a request, and is
// probed by requests instead.
func (s *Server) Probe(ctx context.Context, l route.Leaf) *route.Failure {
	kind, body := "chat", `{"model":%q,"messages":[{"role":"user","content":"Say OK."}],`+
		`"max_tokens":16}`

	switch cmp.Or(l.Model.Meta.Kind, config.KindNamed(l.Target.Model)) {
	case "", "chat":
	case "embedding":
		kind, body = "embeddings", `{"model":%q,"input":"ok"}`
	default:
		return &route.Failure{Class: route.Request}
	}

	ep := endpoints[slices.IndexFunc(endpoints, func(e endpoint) bool { return e.kind == kind })]
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, ep.path, nil)

	c := &call{s: s, ep: ep, w: &recorder{header: http.Header{}}, r: r, cfg: s.Config.Snapshot(),
		key: admin, began: time.Now()}
	c.body = fmt.Appendf(nil, body, l.Model.ID)
	c.fields, _ = shallow.Parse(c.body)
	c.prepare()

	f := c.attempt(ctx, l)
	s.Log.Info("probed aside", "target", l.Credential.Name+"/"+l.Target.Model,
		"back", f == nil, "ms", c.trace[0].Ms)

	return f
}

// Trial is how a test prompt went.
type Trial struct {
	Status int    `json:"status"`
	Answer string `json:"answer"` // the body a client would have got
	Trace  []Step `json:"trace"`
	Ms     int64  `json:"ms"`
}

var admin = &config.Key{ID: "admin", Name: "admin", Enabled: true}

// Try sends one small prompt to a model — one from the config, or one made up to test a
// credential — the way a client's request would go, the log included. What is cooling down is
// asked too when nothing else answers.
func (s *Server) Try(ctx context.Context, m *config.Model) Trial {
	kind, body := "chat", `{"model":%q,"messages":[{"role":"user","content":"Say hello."}]}`

	cfg := s.Config.Snapshot()
	if cfg.Kind(m) == "embedding" {
		kind, body = "embeddings", `{"model":%q,"input":"hello"}`
	}

	ep := endpoints[slices.IndexFunc(endpoints, func(e endpoint) bool { return e.kind == kind })]
	heard := &recorder{header: http.Header{}}
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, ep.path, nil)

	c := &call{s: s, ep: ep, w: heard, r: r, cfg: cfg, key: admin, began: time.Now(), isTest: true}
	c.body = fmt.Appendf(nil, body, m.ID)
	c.fields, _ = shallow.Parse(c.body)

	c.keep()
	c.run(m)

	return Trial{heard.status, heard.body.String(), c.trace, time.Since(c.began).Milliseconds()}
}

// recorder is a client that only wants to know what it would have been told.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) WriteHeader(status int)      { r.status = status }
func (r *recorder) Write(p []byte) (int, error) { return r.body.Write(p) }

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
	c.leaf = l
	l = c.leveled(l)
	step := Step{
		Model: l.Model.ID, ID: l.Credential.ID, Credential: l.Credential.Name,
		Upstream: l.Target.Model,
	}
	began := time.Now()
	c.s.asks(c.running, l.Credential.ID, l.Target.Model)

	if target := l.Credential.ID + " " + l.Target.Model; target != c.last {
		c.last = target
		c.targets++
	}

	// What a failed attempt counted is not what the target that answers spent.
	c.usage = dialect.Usage{}

	f := c.send(ctx, l, &step)
	if f != nil {
		f.Message = upstream.Hush(l.Credential, f.Message)
	}

	// An upstream that does not count or compact answers 404, and one that does limits it apart
	// from generation. Neither says anything against its models.
	if f != nil && (c.ep.kind == "count_tokens" || c.ep.kind == "compact") &&
		(f.Class == route.NotFound || f.Class == route.RateLimit) {
		f.Class = route.Request
	}

	// Nor does the 404 of one that only chats, asked for an embedding or a picture. One whose kind
	// is not known may not be there at all, unless it has answered before.
	if f != nil && f.Class == route.NotFound && c.ep.kind != c.ep.api {
		kind := c.cfg.Kind(l.Model)
		if kind == "chat" || kind == "" && c.s.Router.HasAnswered(c.leaf) {
			f.Class = route.Request
		}
	}

	step.Ms = time.Since(began).Milliseconds()
	if f != nil {
		if ctx.Err() == nil {
			c.s.asks(c.running, "", "") // it may have to wait for the next
		}

		step.Class, step.Status, step.Note = f.Class, f.Status, f.Message

		// The connection was dropped here, which says nothing against the upstream.
		if f.Class == route.Network && errors.Is(ctx.Err(), context.Canceled) {
			step.Class, step.Note = route.Cancelled, ""
		}

		if f.Wait > 0 {
			step.Wait = f.Wait.Round(time.Second).String()
		}

		// As the walk ends: the first refusal of the request goes before what failed after it, but
		// not before the client leaving.
		if !c.refused || ctx.Err() != nil {
			c.failed, c.refused = l, f.Class == route.Request
		}
	}

	c.trace = append(c.trace, step)

	return f
}

// pass notes in the trace a target that was not asked. A test comes back to it.
func (c *call) pass(l route.Leaf, why route.Class, left time.Duration) {
	if c.isTest {
		return
	}

	l = c.leveled(l)
	step := Step{
		Model: l.Model.ID, ID: l.Credential.ID, Credential: l.Credential.Name,
		Upstream: l.Target.Model, Skipped: true, Class: why,
	}
	if left >= time.Second {
		step.Wait = left.Round(time.Second).String()
	}

	c.trace = append(c.trace, step)
}

// attempts is how often the request was sent to a target so far.
func (c *call) attempts() int {
	n := 0
	for _, s := range c.trace {
		if !s.Skipped {
			n++
		}
	}

	return n
}

// outgoing is what one attempt sends.
type outgoing struct {
	path        string
	contentType string
	body        []byte
	header      http.Header // the client's, for the vendor headers that pass on

	fields  *shallow.Object  // the top level of a JSON body
	via     string           // the dialect it was translated into; "" on the pipe
	request *dialect.Request // what it was translated from
	moved   string           // the effort that is not at the level asked for
}

// send asks one target: in the client's own bytes when the credential speaks the client's
// dialect, translated when it speaks another. A target that refuses the request and says
// what it will not take is asked again without it, and remembered once that works.
func (c *call) send(ctx context.Context, l route.Leaf, step *Step) *route.Failure {
	if kind, _ := c.untaken(l.Model.Meta.Input); kind != "" {
		f := unfit("%s takes no %s", l.Model.ID, kind)
		f.Unfit = l.Model.ID != c.model // or its other targets take no more than this one

		return f
	}

	if held := c.holder(); held != "" && held != l.Credential.ID {
		return refusal("the account that made the response it continues is not available here: " +
			"send the whole conversation, without previous_response_id")
	}

	cr := l.Credential
	if cr.Method != "http" {
		return c.asked(ctx, l, step)
	}

	var (
		generates = c.ep.kind == c.ep.api
		pipe      = slices.Contains(cr.APIs, c.ep.api)
		to        = c.ep.kind
	)

	switch {
	case pipe && !(generates && cr.Compat.Over(l.Target.Compat).NoPipe):
	case generates:
		pipe, to = false, c.spoken(cr)
	case c.ep.kind == "count_tokens":
		return refusal("%s counts no tokens", cr.Name)
	default:
		to = ""
	}

	if to == "" {
		return unfit("%s does not serve %s", l.Model.ID, c.ep.path)
	}

	// As the target has said before, or will below.
	if to == dialect.Chat && c.s.known(target(l, to)).ByResponses && c.canRespond(cr) {
		pipe, to = false, dialect.Responses
	}

	about := target(l, to)
	know, before := c.s.known(about), len(step.Learned)

	for {
		var (
			out outgoing
			err error
			t   = termsOf(l, to, know, c.cfg.Settings.OptOut)
		)

		if pipe {
			out, err = c.piped(l, t)
		} else {
			out, err = c.translated(l, t)
		}

		if err != nil {
			return refusal("%v", err)
		}

		step.Via, step.Note = out.via, noted(nil, out.moved)
		if out.request != nil {
			step.Note = noted(out.request.Notes, out.moved)
		}

		f := c.post(ctx, l, out)
		if len(step.Learned) > before && (f == nil || c.committed) {
			c.s.learn(about, know)
			c.s.Log.Info("learned", "credential", cr.Name, "model", l.Target.Model, "dialect", to,
				"lessons", strings.Join(step.Learned, "; "))
		}

		// A lesson is only to be had from a dialect, about a body that was JSON.
		if f == nil || f.Class != route.Request || c.committed || len(step.Learned) == 3 ||
			paths[to] == "" || out.fields == nil {
			return f
		}

		if to == dialect.Chat && quirk.WantsResponses(f.Message) && c.canRespond(cr) {
			told := c.s.known(about)
			told.ByResponses = true
			c.s.learn(about, told)
			step.Learned = append(step.Learned, "byResponses: tools go over Responses")

			return c.send(ctx, l, step)
		}

		next, lesson, ok := know.Teach(f.Message, out.fields)
		if !ok {
			return f
		}

		know, step.Learned = next, append(step.Learned, lesson)
	}
}

// noted is what the trace says of an attempt that answered.
func noted(notes []string, moved string) string {
	if moved != "" {
		notes = slices.Concat(notes, []string{moved})
	}

	return strings.Join(notes, "; ")
}

// post sends a body and carries the answer back.
func (c *call) post(ctx context.Context, l route.Leaf, out outgoing) *route.Failure {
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

	if c.kept != nil {
		c.kept.Sent, c.received = out.body, store.Clip{}

		if out.fields == nil {
			c.kept.Sent = note(out.contentType)
		}
	}

	ask := func(cr *config.Credential) (*http.Response, error) {
		return upstream.Post(ctx, cr, l.Target.Model, out.path, out.contentType, out.body, out.header)
	}

	res, err := ask(l.Credential)

	// A token can be withdrawn before its time: a new one is asked for, once.
	if err == nil && res.StatusCode == http.StatusUnauthorized && l.Credential.Auth == "oauth" {
		if renewed, lost := c.s.Tokens.Renew(ctx, l.Credential); lost == nil {
			res.Body.Close()
			res, err = ask(renewed)
		}
	}

	if err != nil {
		return quiet.lost("could not reach the upstream: " + err.Error())
	}
	defer res.Body.Close()

	if c.s.Seen != nil {
		c.s.Seen(l.Credential.ID, res.Header)
	}

	isRefused := res.StatusCode/100 != 2 // said in words, whatever it is labelled

	switch kind := res.Header.Get("Content-Type"); {
	case c.kept == nil:
	case textual(kind) || isRefused:
		res.Body = struct {
			io.Reader
			io.Closer
		}{io.TeeReader(res.Body, &c.received), res.Body}
	default:
		c.received.Write(note(kind))
	}

	if isRefused {
		said, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))

		return route.Classify(res.StatusCode, res.Header, said, time.Now())
	}

	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))

	// Some send an answer under the name of plain text or of a page.
	if media != "application/json" && media != "text/event-stream" {
		head := beginning(res)

		switch {
		case media == "text/html" && bytes.HasPrefix(head, []byte("<")):
			return webPage(res)
		case !slices.Contains(answering, c.ep.kind):
		case bytes.HasPrefix(head, []byte("data:")), bytes.HasPrefix(head, []byte("event:")):
			media = "text/event-stream"
		default:
			media = "application/json"
		}
	}

	// Some stream whether asked to or not, and some never do. A client reads only what it asked
	// for, so such an answer is translated, though both sides speak the same.
	isStream := media == "text/event-stream"
	isOther := isStream != c.stream && (isStream || media == "application/json")
	if out.request == nil && isOther && paths[c.ep.kind] != "" {
		if req, err := c.request(); err == nil {
			out.request, out.via = req, c.ep.api
		}
	}

	switch {
	case out.request != nil:
		return c.relay(l, res, quiet, out, isStream)
	case isStream && c.ep.kind == c.ep.api:
		return c.pipeEvents(l, res, quiet)
	case media == "application/json":
		return c.pipeWhole(l, res, quiet)
	case isStream:
		return c.pipeForwarded(l, res, quiet)
	}

	return c.pipeBytes(l, res, quiet)
}

// answering are the kinds whose whole answers have what was asked for in a list by one of these
// names.
var (
	answering = []string{"chat", "completions", "messages", "responses", "embeddings"}
	answers   = []string{"choices", "content", "output", "data"}
)

// beginning is how an answer starts, once it does. All of it is still there to be read.
func beginning(res *http.Response) []byte {
	body := bufio.NewReader(res.Body)
	res.Body = struct {
		io.Reader
		io.Closer
	}{body, res.Body}

	_, _ = body.Peek(1)
	head, _ := body.Peek(body.Buffered())

	return bytes.TrimSpace(head)
}

// webPage is the failure of an upstream that sent a page where a model's answer belongs: its
// address leads to a site, or something in between has stepped in.
func webPage(res *http.Response) *route.Failure {
	said, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	message := "a web page came in place of an answer: " + dialect.ParseError(said).Message

	return &route.Failure{
		Class: route.Server, Status: res.StatusCode,
		Error: dialect.Error{Type: "api_error", Message: message},
	}
}

// unanswered is the failure of an upstream whose whole answer has none in it. Some say what went
// wrong in such a one, with the status it should have had as a code: {"code":401,"msg":"…"}.
func unanswered(kind string, res *http.Response, body []byte) *route.Failure {
	o, err := shallow.Parse(body)
	isAnswer := err == nil && slices.ContainsFunc(answers, func(field string) bool {
		return o.Get(field).Kind() == '['
	})

	if isAnswer || !slices.Contains(answering, kind) {
		return nil
	}

	status := res.StatusCode
	if code, _ := strconv.Atoi(dialect.ParseError(body).Code); code >= 400 && code < 600 {
		status = code
	}

	return route.Classify(status, res.Header, body, time.Now())
}

// spoken is the dialect a credential is asked in when the client's bytes will not do: the
// client's own if it has it, else the first it lists that can say the request. One that
// refuses it is asked only when none can, so the refusal is heard.
func (c *call) spoken(cr *config.Credential) string {
	if c.ep.api != dialect.Completions && slices.Contains(cr.APIs, c.ep.api) {
		return c.ep.api
	}

	// Responses has no stop sequences: a request with them goes elsewhere if it can.
	req, _ := c.request()
	stops := req != nil && len(req.Stop) > 0

	var last, refused string
	for _, api := range cr.APIs {
		if api == dialect.Completions {
			continue
		}

		if req != nil {
			if _, err := dialect.For(api).Render(req, dialect.Options{}); err != nil {
				refused = cmp.Or(refused, api)
				continue
			}
		}

		if api == dialect.Responses && stops {
			last = api
			continue
		}

		return api
	}

	return cmp.Or(last, refused)
}

// canRespond is whether a chat request with tools can be put to cr over Responses instead.
func (c *call) canRespond(cr *config.Credential) bool {
	req, err := c.request()
	if err != nil || len(req.Tools) == 0 || len(req.Stop) > 0 ||
		!slices.Contains(cr.APIs, dialect.Responses) {
		return false
	}

	_, err = dialect.For(dialect.Responses).Render(req, dialect.Options{})

	return err == nil
}

// piped is the client's body made ready for a target: the model renamed, fitted to what
// the target takes, everything else as it came.
func (c *call) piped(l route.Leaf, t terms) (outgoing, error) {
	out := outgoing{path: c.ep.path, contentType: "application/json", header: c.r.Header}

	if c.fields == nil {
		body, err := formWithModel(c.body, c.boundary, l.Target.Model)
		out.body, out.contentType = body, c.r.Header.Get("Content-Type")

		return out, err
	}

	o := c.fields.Clone()
	o.SetValue("model", l.Target.Model)

	if _, worded := c.untaken(l.Model.Meta.Input); worded {
		dialect.WordFiles(o)
	}

	switch {
	case !c.stream || c.ep.kind != dialect.Chat && c.ep.kind != dialect.Completions:
	case t.compat.NoStreamUsage:
		o.Delete("stream_options") // the upstream refuses it, whoever asks
	case c.ep.kind == dialect.Chat:
		o.Merge([]byte(`{"stream_options":{"include_usage":true}}`))
	}

	// An endpoint that caches by key is given one, as a translated request would be.
	keyed := c.ep.kind == dialect.Chat || c.ep.kind == dialect.Responses
	if session := c.session(); keyed && t.compat.PromptCacheKey && session != "" &&
		!o.Has("prompt_cache_key") {
		o.SetValue("prompt_cache_key", dialect.CacheKey(session))
	}

	// Where that takes the thinking before an open tool call, there can be none after it.
	mute := false
	if dialect.Unthink(o, t.know.NoThinking) && t.to == dialect.Messages {
		req, err := c.request()
		if err == nil && t.know.NoThinking {
			req = req.WithoutThinking()
		}

		mute = err == nil && req.Unthought()
	}

	out.moved = t.fit(o, l, c.intent(effort.Read(c.fields)), effort.Target{Mute: mute})
	out.body, out.fields = o.Bytes(), o

	return out, nil
}

// extra lays the extra JSON of the credential and then of the target over a body.
func extra(o *shallow.Object, l route.Leaf, kind string) {
	for _, patch := range []jsontext.Value{l.Credential.Extra[kind], l.Target.Extra[kind]} {
		if patch != nil {
			o.Merge(patch)
		}
	}
}

// commit starts the answer. From here on no other target can take over.
func (c *call) commit(l route.Leaf, status int, contentType string) {
	h := c.w.Header()
	h.Set("Content-Type", contentType)
	h.Set("X-Gyrouter-Model", l.Model.ID)
	h.Set("X-Gyrouter-Credential", l.Credential.Name)
	h.Set("X-Gyrouter-Attempts", strconv.Itoa(c.attempts()+1))

	if strings.HasPrefix(contentType, "text/event-stream") {
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no") // nginx, when one stands in front
	}

	c.w.WriteHeader(status)
	c.committed, c.served, c.first = true, l, time.Now()
	c.s.Router.Answering(c.leaf)
}

// fail tells the client that no target answered, and returns the status it was told. The
// status follows what kind of failure it was, not the upstream's own status line: an
// upstream's 401 is the router's problem, not a reason for a client to doubt its key.
func (c *call) fail(f *route.Failure) int {
	status, kind := http.StatusBadGateway, "api_error"

	switch f.Class {
	case route.Cancelled:
		if context.Cause(c.r.Context()) != errStopped {
			return 499 // the client has left: there is nobody to tell
		}

		status, f.Message = 499, errStopped.Error()
		if c.s.isClosing() {
			status = http.StatusServiceUnavailable // which a client tries again
		}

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

	// "Incorrect API key" would otherwise be taken for the client's own.
	if f.Message != "" && f.Status != 0 && f.Class != route.Request {
		message = "the upstream said: " + message
	}

	code := f.Code

	switch {
	case isLasting(f):
		// Clients would wait for it in silence, for hours. Codex goes by the pair, the rest by
		// the header.
		c.w.Header().Set("x-should-retry", "false")
		if c.ep.dialect == dialect.Responses {
			kind, code = "usage_limit_reached", "spend_limit_reached"
		}

	case f.IsTooLong():
		// Said so that the client knows it, and compacts the conversation.
		if c.ep.dialect == dialect.Responses {
			code = "context_length_exceeded"
		}
		if c.ep.dialect == dialect.Messages && !strings.Contains(message, "prompt is too long") {
			message += " (capability_rejected: prompt_too_long)"
		}
	}

	refuse(c.w, c.ep, status, kind, code, message)

	return status
}

// isLasting tells a refusal that asking again will not change soon: a key's tokens for the day
// are spent, or everything the model has is parked, spent or signed out.
func isLasting(f *route.Failure) bool {
	if f.Code == "key_limit" {
		return f.Class == route.Quota
	}

	return f.Lasting
}

func (c *call) record(model string, status int, f *route.Failure) {
	attrs := []any{
		"path", c.ep.path, "model", model, "key", c.key.Name, "status", status,
		"attempts", c.attempts(), "ms", time.Since(c.began).Milliseconds(),
	}

	if f != nil {
		attrs = append(attrs, "error", f.Class, "said", f.Message)
	}

	if c.committed {
		attrs = append(attrs, "served", c.served.Model.ID, "credential", c.served.Credential.Name,
			"in", c.usage.Input, "out", c.usage.Output, "cached", c.usage.CacheRead,
			"cost", cost(c.usage, c.served.Model.Meta.Price))
	}

	c.s.Log.Info("request", attrs...)

	row := store.Request{
		TS: c.began.UnixMilli(), Key: c.key.ID, Model: model, API: c.ep.kind, Stream: c.stream,
		Status: status, Attempts: c.targets, Duration: time.Since(c.began).Milliseconds(),
		Input: c.usage.Input, Output: c.usage.Output, CacheRead: c.usage.CacheRead,
		CacheWrite: c.usage.CacheWrite, Reasoning: c.usage.Reasoning, Client: Client(c.r),
	}

	// A count nobody could give was estimated here: no target answered, and none failed.
	if f == nil && !c.committed {
		row.Attempts = 0
	}

	if f != nil {
		row.Error = string(f.Class)

		// Its key's limit or being off, no such model, or no target free: no upstream said any of it.
		if row.Attempts == 0 && f.Class != route.Cancelled {
			row.Error = "unasked"
			own := []string{"key_limit", "key_off", "model_not_found", "model_denied"}
			if slices.Contains(own, f.Code) {
				row.Error = f.Code
			} else {
				row.Credential, row.Upstream = c.away()
			}

			c.trace = append(c.trace, Step{Class: f.Class, Note: f.Message})
		}
	}

	// A name or an error in it is as a client or an upstream wrote it.
	row.Trace, _ = json.Marshal(c.trace, jsontext.AllowInvalidUTF8(true))

	if c.committed {
		row.Served, row.Credential = c.served.Model.ID, c.served.Credential.ID
		row.Upstream = c.served.Target.Model
		row.TTFT = c.first.Sub(c.began).Milliseconds()
		row.Cost = cost(c.usage, c.served.Model.Meta.Price)
		row.Attempts += c.passedOver()
	} else if f != nil && c.failed.Credential != nil {
		row.Credential, row.Upstream = c.failed.Credential.ID, c.failed.Target.Model
	}

	if c.kept != nil {
		c.kept.Received, c.kept.Response = c.received.Bytes(), c.response.Bytes()

		if kind := c.w.Header().Get("Content-Type"); len(c.kept.Response) > 0 && !textual(kind) {
			c.kept.Response = note(kind)
		}

		row.Bodies = c.kept
	}

	c.s.Store.Add(row)
}

// away is the target to look at where none was free: rather one that will not come back by
// itself. The log shows the same one.
func (c *call) away() (credential, upstream string) {
	passing := []route.Class{"", route.Quota, route.RateLimit, route.Overloaded} // "" is busy

	var found Step
	for _, s := range c.trace {
		if !s.Skipped {
			continue
		}

		if !slices.Contains(passing, s.Class) {
			return s.ID, s.Upstream
		}

		if found.ID == "" || found.Class == "" && s.Class != "" {
			found = s
		}
	}

	return found.ID, found.Upstream
}

// passedOver counts the targets that were cooling down when their turn came, ahead of the one
// that answered: that one may have been waited for.
func (c *call) passedOver() int {
	n := 0
	for _, s := range c.trace {
		if s.Credential == c.served.Credential.Name && s.Upstream == c.served.Target.Model {
			break
		}

		if s.Skipped && s.Class != "" {
			n++
		}
	}

	return n
}

// cost is what an answer came to in USD: the four counts at the model's four prices. What a
// cache holds costs as much as any input where it has no price of its own.
func cost(u dialect.Usage, p config.Price) float64 {
	return (float64(u.Input)*p.Input + float64(u.Output)*p.Output +
		float64(u.CacheRead)*cmp.Or(p.CacheRead, p.Input) +
		float64(u.CacheWrite)*cmp.Or(p.CacheWrite, p.Input)) / 1e6
}

// intent is what the client asked of thinking: in its body, else in the model's name.
func (c *call) intent(read effort.Intent) effort.Intent {
	if read == (effort.Intent{}) && c.level != "" {
		return effort.Intent{Level: c.level}
	}

	return read
}

// leveled is a leaf whose upstream has a model for each level, as agy's
// gemini-helium-low … -xhigh, and is set to one of them as gemini-helium-{effort}: the level
// settled on the target's levels takes the placeholder's place. A request that names none
// gets the default, else medium or the nearest the model has.
func (c *call) leveled(l route.Leaf) route.Leaf {
	if !strings.Contains(l.Target.Model, "{effort}") {
		return l
	}

	var read effort.Intent
	if c.fields != nil {
		read = effort.Read(c.fields)
	}

	efforts := levels(l)

	ch := c.intent(read).For(efforts)
	if ch.Level == "" {
		ch = effort.Intent{Level: "medium"}.For(efforts)
	}

	t := *l.Target
	t.Model = strings.ReplaceAll(t.Model, "{effort}", ch.Literal)
	l.Target = &t

	return l
}

// untaken is the first kind of media in a generation request that a model taking only input
// does not take; "" when it takes them all, or when nobody said what it takes. A text file
// counts as text, and worded says one must be written out as its words: the model takes
// no files, so the request is translated, not piped.
func (c *call) untaken(input []string) (kind string, worded bool) {
	if len(input) == 0 || c.ep.kind != c.ep.api {
		return "", false
	}

	req, err := c.request()
	if err != nil {
		return "", false // the attempt itself says what is wrong with it
	}

	for _, m := range req.Messages {
		for _, b := range m.Blocks {
			inner := []dialect.Block{b}
			if b.Result != nil {
				inner = append(inner, b.Result.Blocks...)
			}

			for _, b := range inner {
				if b.Media == nil {
					continue
				}

				kind := b.Kind
				if _, ok := b.Media.Words(); ok && !slices.Contains(input, "file") {
					kind, worded = "text", true
				}

				if !slices.Contains(input, kind) {
					return kind, false
				}
			}
		}
	}

	return "", worded
}

var errStopped = errors.New("the request was stopped by gyrouter")

func refusal(format string, args ...any) *route.Failure {
	return &route.Failure{
		Class:  route.Request,
		Status: http.StatusBadRequest,
		Error:  dialect.Error{Type: "invalid_request_error", Message: fmt.Sprintf(format, args...)},
	}
}

// unfit is a refusal by one target of what another may take.
func unfit(format string, args ...any) *route.Failure {
	f := refusal(format, args...)
	f.Unfit = true

	return f
}
