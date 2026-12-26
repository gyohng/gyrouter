package admin

import (
	"cmp"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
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

// inDocker tells whether this is a container that knows the machine it is on by a name of its
// own. On the host's network it does not, and localhost is the machine.
var inDocker = sync.OnceValue(func() bool {
	if _, err := os.Stat("/.dockerenv"); err != nil {
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	_, err := net.DefaultResolver.LookupHost(ctx, "host.docker.internal")
	return err == nil
})

// State is what the router knows that the config does not say.
type State struct {
	Version  string                   `json:"version"`
	Started  int64                    `json:"started"` // unix milliseconds
	Cooling  []route.Cooling          `json:"cooling"`
	Running  []proxy.Running          `json:"running"`
	Answered map[string]time.Time     `json:"answered"` // when each target last answered
	Learned  map[string]quirk.Learned `json:"learned"`  // by target
	Sandbox  string                   `json:"sandbox"`  // what auto means on this machine
	Boxes    []string                 `json:"boxes"`    // the sandboxes that work on it
	Lacking  []string                 `json:"lacking"`  // the programs it takes to run a CLI and are not here
	Logged   int64                    `json:"logged"`   // the id of the request logged last
	Unlogged string                   `json:"unlogged"` // why the requests since are not; empty while they are

	Tailscale tailnet.Status `json:"tailscale"`
	Domains   []string       `json:"domains"`  // served over built-in TLS
	InDocker  bool           `json:"inDocker"` // this machine is host.docker.internal
}

func (s *Server) now() (State, error) {
	cooling, answered := s.Router.State()
	logged, err := s.Store.Last()

	return State{
		Version: s.Version, Started: started.UnixMilli(),
		Cooling: route.Asked(s.Config.Snapshot(), cooling),
		Running: s.Proxy.Running(), Answered: answered, Learned: s.Proxy.Learned(),
		Sandbox: s.Proxy.Local.Sandbox, Boxes: s.Proxy.Local.Sandboxes, Lacking: upstream.Lacking(),
		Logged: logged, Unlogged: s.Store.Failure(),
		Tailscale: s.Tailnet.Status(), Domains: s.Domains, InDocker: inDocker(),
	}, err
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	st, err := s.now()
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, st)
}

// tailscale saves whether the node is on, its name and Funnel, and brings it up or down to
// match. How that goes comes over the socket.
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

	heard, err := s.Tailnet.Forget(ctx)
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, struct {
		Heard bool `json:"heard"` // by the tailnet
	}{heard})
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

func (s *Server) upstreamModel(w http.ResponseWriter, r *http.Request) {
	cr := s.Config.Snapshot().Credential(r.PathValue("id"))
	if cr == nil {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	name := r.URL.Query().Get("name")

	found, failed := s.known(ctx, cr, []string{name})
	if isBlank(found[0]) {
		refuse(w, http.StatusNotFound, cmp.Or(failed, fmt.Errorf(
			"neither %s nor models.dev says anything of %s", cr.Name, name)))

		return
	}

	reply(w, http.StatusOK, found[0])
}

// beginSignIn starts the sign-in of a credential and answers with the code and the page to
// take it to. How it ended comes over the socket.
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
	until, _ := strconv.ParseInt(q.Get("until"), 10, 64)

	// A client pastes what it was told; the log keeps what the upstream said.
	text := strings.TrimPrefix(q.Get("text"), "the upstream said: ")

	return store.Query{
		From: when(r, "from"), To: cmp.Or(when(r, "to"), time.Now()), ID: id, Before: before,
		Until: until,
		Key:   q.Get("key"), Model: q.Get("model"), Credential: q.Get("credential"),
		Error: q.Get("error"), Outcome: q.Get("outcome"), Text: text,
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

// spent is how many tokens each key has used today, and when that starts over, in unix ms.
func (s *Server) spent(w http.ResponseWriter, r *http.Request) {
	now, used := time.Now(), map[string]int{}

	for _, k := range s.Config.Snapshot().Keys {
		n, err := s.Proxy.Spent(k.ID, now)
		if err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}

		used[k.ID] = n
	}

	reply(w, http.StatusOK, map[string]any{
		"tokens": used,
		"resets": proxy.Resets(now).UnixMilli(),
	})
}

// used answers with when each key, or each model, was last asked for, in unix ms.
func (s *Server) used(w http.ResponseWriter, r *http.Request) {
	list := s.Store.KeysUsed
	if r.PathValue("by") == "models" {
		list = s.Store.ModelsUsed
	}

	used, err := list()
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, used)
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

// price counts what models answered before they had a price at the one they have now.
func (s *Server) price(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Models []string `json:"models"`
	}

	if !read(w, r, &in) {
		return
	}

	for _, m := range s.Config.Snapshot().Models {
		if !slices.Contains(in.Models, m.ID) {
			continue
		}

		if err := s.Store.Price(m.ID, m.Meta.Price); err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}
	}

	reply(w, http.StatusOK, struct{}{})
}

func (s *Server) speeds(w http.ResponseWriter, r *http.Request) {
	speeds, err := s.Store.Speeds(picked(r))
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	reply(w, http.StatusOK, speeds)
}

// readQuota answers with what a tracker shows, and tells the other pages: GET is content with a
// fresh reading, POST asks anew.
func (s *Server) readQuota(w http.ResponseWriter, r *http.Request) {
	cfg, id := s.Config.Snapshot(), r.PathValue("id")

	i := slices.IndexFunc(cfg.Trackers, func(t config.Tracker) bool { return t.ID == id })
	if i < 0 {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	read := s.Quota.Read
	if r.Method == http.MethodPost {
		read = s.Quota.Again
	}

	t := cfg.Trackers[i]
	got := read(r.Context(), t, cfg.Credential(t.Credential))

	// A limit can start over before the refusal said it would.
	if got.HasRoom {
		s.Router.Renewed(t.Credential, time.UnixMilli(got.At))
	}

	// One asked for later may have come first, and is what the others are to see.
	s.Events.Quota(s.Quota.Known([]config.Tracker{t}))
	reply(w, http.StatusOK, got)
}

// figures answers with the numbers an address has for a credential, to choose a tracker's from.
func (s *Server) figures(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Credential string `json:"credential"`
		URL        string `json:"url"`
	}

	if !read(w, r, &in) {
		return
	}

	cr := s.Config.Snapshot().Credential(in.Credential)
	if cr == nil {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	found, err := quota.Figures(ctx, cr, in.URL)
	if err != nil {
		refuse(w, http.StatusBadGateway, err)
		return
	}

	reply(w, http.StatusOK, found)
}
