package admin

import (
	"cmp"
	"context"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/proxy"
	"github.com/gyohng/gyrouter/internal/quirk"
	"github.com/gyohng/gyrouter/internal/quota"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/store"
	"github.com/gyohng/gyrouter/internal/tailnet"
	"github.com/gyohng/gyrouter/internal/upstream"
)

var started = time.Now()

// state is what the router knows that the config does not say.
func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	cooling, busy, answered := s.Router.State()

	reply(w, http.StatusOK, struct {
		Version  string                   `json:"version"`
		Started  int64                    `json:"started"` // unix milliseconds
		Cooling  []route.Cooling          `json:"cooling"`
		Busy     map[string]int           `json:"busy"`     // requests in flight, by credential
		Answered map[string]time.Time     `json:"answered"` // when each target last answered
		Learned  map[string]quirk.Learned `json:"learned"`  // by target
		Sandbox  string                   `json:"sandbox"`  // what auto means on this machine

		Tailscale tailnet.Status `json:"tailscale"`
		Domains   []string       `json:"domains"` // served over built-in TLS
	}{
		s.Version, started.UnixMilli(), cooling, busy, answered, s.Proxy.Learned(),
		s.Proxy.Local.Sandbox, s.Tailnet.Status(), s.Domains,
	})
}

// tailscale saves whether the node is on, its name and Funnel, and brings it up or down to
// match. How that goes comes as tailscale events.
func (s *Server) tailscale(w http.ResponseWriter, r *http.Request) {
	var set config.Tailscale
	if !read(w, r, &set) {
		return
	}

	err := s.Config.Update(func(c *config.Config) error {
		c.Settings.Tailscale = set
		return nil
	})
	if err != nil {
		refuse(w, http.StatusBadRequest, err)
		return
	}

	if set.Enabled {
		go s.Tailnet.Start(set.Hostname, set.Funnel)
	} else {
		go s.Tailnet.Stop()
	}

	reply(w, http.StatusOK, struct{}{})
}

// tailscaleLogin asks for a new link to approve the node with.
func (s *Server) tailscaleLogin(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := s.Tailnet.Login(ctx); err != nil {
		refuse(w, http.StatusBadGateway, err)
		return
	}

	reply(w, http.StatusOK, struct{}{})
}

// forgetTailscale logs the node out of its tailnet, deletes who it was and turns it off.
func (s *Server) forgetTailscale(w http.ResponseWriter, r *http.Request) {
	err := s.Config.Update(func(c *config.Config) error {
		c.Settings.Tailscale.Enabled, c.Settings.Tailscale.Funnel = false, false
		return nil
	})
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := s.Tailnet.Forget(ctx); err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, struct{}{})
}

// instance is what runs here and how much it has kept: Settings reads it when it opens.
func (s *Server) instance(w http.ResponseWriter, r *http.Request) {
	size := func(name string) int64 {
		info, err := os.Stat(filepath.Join(s.Dir, name))
		if err != nil {
			return 0
		}

		return info.Size()
	}

	dir, _ := filepath.Abs(s.Dir)
	rows, _ := s.Store.Count()

	reply(w, http.StatusOK, struct {
		Go     string `json:"go"`
		Dir    string `json:"dir"`
		Config int64  `json:"config"` // bytes
		Log    int64  `json:"log"`    // bytes
		Rows   int    `json:"rows"`
		Certs  []cert `json:"certs"`

		Listeners []Listener `json:"listeners"`
	}{
		Go:  fmt.Sprintf("%s %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH),
		Dir: dir, Config: size("config.json"),
		Log: size("gyrouter.db") + size("gyrouter.db-wal"), Rows: rows,
		Certs: s.certs(r.Context()), Listeners: s.Listeners,
	})
}

// cert is a TLS certificate this instance serves with.
type cert struct {
	Name  string `json:"name"`
	By    string `json:"by"`             // ACME | Tailscale
	Until int64  `json:"until,omitzero"` // unix milliseconds; none issued yet without
}

func (s *Server) certs(ctx context.Context) []cert {
	certs := []cert{}

	for _, domain := range s.Domains {
		data, _ := os.ReadFile(filepath.Join(s.Dir, "acme", domain)) // autocert's cache
		certs = append(certs, cert{Name: domain, By: "ACME", Until: until(data)})
	}

	if st := s.Tailnet.Status(); st.HTTPS {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		data, err := s.Tailnet.Cert(ctx)
		if err != nil {
			s.Log.Warn("the tailnet certificate was not read", "err", err)
		}

		certs = append(certs, cert{Name: st.Name, By: "Tailscale", Until: until(data)})
	}

	return certs
}

// until is when the first certificate in PEM data runs out, in unix milliseconds; 0 for none.
func until(data []byte) int64 {
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != "CERTIFICATE" {
			continue
		}

		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return 0
		}

		return c.NotAfter.UnixMilli()
	}

	return 0
}

// reset ends a cooldown — a target's, or a credential's with all its targets — or forgets
// what a target has taught.
func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cooldown string `json:"cooldown"` // "<credential>/<upstream model>", or a credential's id
		Learned  string `json:"learned"`  // "<credential>/<upstream model>/<dialect>"
	}

	if !read(w, r, &in) {
		return
	}

	if in.Cooldown != "" {
		s.Router.Reset(in.Cooldown)
	}

	if in.Learned != "" {
		if err := s.Proxy.Forget(in.Learned); err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}

		s.Events.State()
	}

	reply(w, http.StatusOK, struct{}{})
}

// test sends one small prompt to a model, or to a credential under an upstream model's
// name, and answers with how it went.
func (s *Server) test(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model      string `json:"model"`
		Credential string `json:"credential"`
		Upstream   string `json:"upstream"`
	}

	if !read(w, r, &in) {
		return
	}

	cfg := s.Config.Snapshot()
	m := cfg.Model(in.Model)

	switch {
	case m != nil:
	case cfg.Credential(in.Credential) != nil && in.Upstream != "":
		m = alone(cfg, in.Credential, in.Upstream)
	default:
		refuse(w, http.StatusBadRequest,
			errors.New("name a model, or a credential and a model of its upstream"))

		return
	}

	// Asked in chat, an upstream without one answers 404, which would cool a healthy target.
	switch kind := cfg.Kind(m); kind {
	case "", "chat", "embedding":
	default:
		refuse(w, http.StatusBadRequest, fmt.Errorf(
			"a test only says hello, which tells nothing of a model for %s", kind))

		return
	}

	reply(w, http.StatusOK, s.Proxy.Try(r.Context(), m))
}

// alone is an upstream's model with one credential to reach it: as a model here that uses it
// has it set up, its kind and effort levels too, or else bare.
func alone(cfg *config.Config, credential, name string) *config.Model {
	for _, m := range cfg.Models {
		for _, t := range m.Targets {
			if t.Credential == credential && t.Model == name {
				t.Parked = false
				return &config.Model{
					ID: name, Targets: []config.Target{t}, Efforts: m.Efforts, Meta: m.Meta,
				}
			}
		}
	}

	return &config.Model{ID: name, Targets: []config.Target{{Credential: credential, Model: name}}}
}

func (s *Server) upstreamModels(w http.ResponseWriter, r *http.Request) {
	cr := s.Config.Snapshot().Credential(r.PathValue("id"))
	if cr == nil {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	models, err := s.listed(ctx, cr)
	if err != nil {
		refuse(w, http.StatusBadGateway, err)
		return
	}

	if err := s.Catalog.Describe(ctx, cr, models); err != nil {
		s.Log.Warn("models are listed without their details", "err", err)
	}

	reply(w, http.StatusOK, models)
}

func (s *Server) listed(ctx context.Context, cr *config.Credential) ([]upstream.Listed, error) {
	list := upstream.Models
	if cr.Method != "http" {
		list = s.Proxy.Local.Models
	}

	models, err := list(ctx, cr)

	return upstream.Families(models), err
}

// upstreamModel is all there is to learn of one model of an upstream, listed there or not.
func (s *Server) upstreamModel(w http.ResponseWriter, r *http.Request) {
	cr := s.Config.Snapshot().Credential(r.PathValue("id"))
	if cr == nil {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	name := r.URL.Query().Get("name")
	found := []upstream.Listed{{ID: name}}

	models, unlisted := s.listed(ctx, cr)
	for _, m := range models {
		if m.ID == name {
			found[0] = m
		}
	}

	failed := cmp.Or(s.Catalog.Describe(ctx, cr, found), unlisted)

	if m := found[0]; m.Name == "" && m.Context == 0 && m.MaxOutput == 0 && len(m.Efforts) == 0 &&
		len(m.Input) == 0 {
		refuse(w, http.StatusNotFound, cmp.Or(failed, fmt.Errorf(
			"neither %s nor models.dev says anything of %s", cr.Name, name)))

		return
	}

	reply(w, http.StatusOK, found[0])
}

// beginSignIn starts the sign-in of a credential and answers with the code and the page to
// take it to. How it ended comes as an event.
func (s *Server) beginSignIn(w http.ResponseWriter, r *http.Request) {
	cr := s.Config.Snapshot().Credential(r.PathValue("id"))

	switch {
	case cr == nil:
		refuse(w, http.StatusNotFound, errMissing)
		return
	case cr.Auth != "oauth":
		refuse(w, http.StatusBadRequest, fmt.Errorf("%s has a key and does not sign in", cr.Name))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	device, err := s.Tokens.SignIn(ctx, cr)
	if err != nil {
		refuse(w, http.StatusBadGateway, err)
		return
	}

	reply(w, http.StatusOK, device)
}

// when reads a time given in unix milliseconds; the zero time when it is not there.
func when(r *http.Request, name string) time.Time {
	ms, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	if err != nil {
		return time.Time{}
	}

	return time.UnixMilli(ms)
}

// picked reads which rows of the log a page asks about; To is now when it is not given.
func picked(r *http.Request) store.Query {
	q := r.URL.Query()
	id, _ := strconv.ParseInt(q.Get("id"), 10, 64)
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)

	return store.Query{
		From: when(r, "from"), To: cmp.Or(when(r, "to"), time.Now()), ID: id, Before: before,
		Key: q.Get("key"), Model: q.Get("model"), Credential: q.Get("credential"),
		Error: q.Get("error"), Outcome: q.Get("outcome"), Text: q.Get("text"),
	}
}

func (s *Server) requests(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.Requests(picked(r))
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, rows)
}

func (s *Server) running(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, s.Proxy.Running())
}

// stop cancels a running request; its row in the log says so.
func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	s.Proxy.Stop(id)

	reply(w, http.StatusOK, struct{}{})
}

// bodies answers with the four payloads kept of one request, as text, or with none of them:
// most rows have nothing kept once bodies are off or trimmed, and that is no error.
func (s *Server) bodies(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)

	b, err := s.Store.Bodies(id)

	switch {
	case err != nil:
		refuse(w, http.StatusInternalServerError, err)
	case b == nil:
		reply(w, http.StatusOK, struct{}{})
	default:
		reply(w, http.StatusOK, map[string]string{
			"request": string(b.Request), "sent": string(b.Sent),
			"received": string(b.Received), "response": string(b.Response),
		})
	}
}

func (s *Server) analytics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	var by []string
	if q.Get("by") != "" {
		by = strings.Split(q.Get("by"), ",")
	}

	bucket, err := time.ParseDuration(cmp.Or(q.Get("bucket"), "0s"))
	if err != nil {
		refuse(w, http.StatusBadRequest, errors.New("bucket is a length of time, like 1h"))
		return
	}

	sums, err := s.Store.Analytics(picked(r), by, bucket)
	if err != nil {
		refuse(w, http.StatusBadRequest, err)
		return
	}

	reply(w, http.StatusOK, sums)
}

func (s *Server) speeds(w http.ResponseWriter, r *http.Request) {
	points, err := s.Store.Speeds(picked(r))
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, points)
}

// quota answers with what every tracker shows, by tracker.
func (s *Server) quota(w http.ResponseWriter, r *http.Request) {
	cfg := s.Config.Snapshot()
	shown := make([]quota.Reading, len(cfg.Trackers))

	var wg sync.WaitGroup

	for i, t := range cfg.Trackers {
		wg.Go(func() { shown[i] = s.Quota.Read(r.Context(), t, cfg.Credential(t.Credential)) })
	}

	wg.Wait()

	byTracker := map[string]quota.Reading{}
	for i, t := range cfg.Trackers {
		byTracker[t.ID] = shown[i]
	}

	reply(w, http.StatusOK, byTracker)
}

// readQuota reads one tracker anew.
func (s *Server) readQuota(w http.ResponseWriter, r *http.Request) {
	cfg, id := s.Config.Snapshot(), r.PathValue("id")

	i := slices.IndexFunc(cfg.Trackers, func(t config.Tracker) bool { return t.ID == id })
	if i < 0 {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	t := cfg.Trackers[i]

	reply(w, http.StatusOK, s.Quota.Again(r.Context(), t, cfg.Credential(t.Credential)))
}

// Events is what the open pages are told as it happens. The zero value is ready.
type Events struct {
	mu     sync.Mutex
	subs   map[chan string]bool
	closed bool
}

// Close ends every open stream: a server waits for its connections before it stops, and
// these would never finish by themselves.
func (e *Events) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()

	for sub := range e.subs {
		close(sub)
	}

	e.subs, e.closed = nil, true
}

// Request tells of a request that has just been logged.
func (e *Events) Request(r store.Request) {
	data, _ := json.Marshal(r)
	e.publish("request", string(data))
}

// Running tells what is being answered now.
func (e *Events) Running(all []proxy.Running) {
	data, _ := json.Marshal(all)
	e.publish("running", string(data))
}

// State tells that a cooldown began or ended, or something was learned or forgotten: the
// page asks for the state again.
func (e *Events) State() { e.publish("state", "{}") }

// SignIn tells how the sign-in of a credential ended; without a failure it went well.
func (e *Events) SignIn(credential, failure string) {
	data, _ := json.Marshal(struct {
		Credential string `json:"credential"`
		Error      string `json:"error"`
	}{credential, failure})
	e.publish("signin", string(data))
}

// Tailscale tells where the node is now.
func (e *Events) Tailscale(st tailnet.Status) {
	data, _ := json.Marshal(st)
	e.publish("tailscale", string(data))
}

func (e *Events) publish(event, data string) {
	frame := "event: " + event + "\ndata: " + data + "\n\n"

	e.mu.Lock()
	defer e.mu.Unlock()

	for sub := range e.subs {
		select {
		case sub <- frame:
		default:
			// A page too slow to keep up is let go; it reconnects and reads afresh.
			delete(e.subs, sub)
			close(sub)
		}
	}
}

func (e *Events) serve(w http.ResponseWriter, r *http.Request) {
	sub := make(chan string, 256)

	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}

	if e.subs == nil {
		e.subs = map[chan string]bool{}
	}

	e.subs[sub] = true
	e.mu.Unlock()

	defer func() {
		e.mu.Lock()
		delete(e.subs, sub)
		e.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")

	out := http.NewResponseController(w)
	fmt.Fprint(w, ": hello\n\n")
	out.Flush()

	// A line now and then keeps a proxy from closing a quiet stream.
	alive := time.NewTicker(25 * time.Second)
	defer alive.Stop()

	for {
		select {
		case frame, ok := <-sub:
			if !ok {
				return
			}

			fmt.Fprint(w, frame)
		case <-alive.C:
			fmt.Fprint(w, ": still here\n\n")
		case <-r.Context().Done():
			return
		}

		if out.Flush() != nil {
			return
		}
	}
}
