// Package proxy is the API clients call. It authenticates a request, finds its model, walks
// the model's targets and carries the answer back.
package proxy

import (
	"log/slog"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/effort"
	"github.com/gyohng/gyrouter/internal/quirk"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/store"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// maxBody caps a request. Base64 images and audio are large.
const maxBody = 64 << 20

type Server struct {
	Config *config.File
	Router *route.Router
	Store  *store.Store
	Log    *slog.Logger

	Local  *upstream.Local  // runs the credentials that are processes
	Tokens *upstream.Tokens // renews what a signed-in credential holds

	// Seen, when set, is shown the headers of every answer a credential gives.
	Seen func(credential string, h http.Header)

	// Moved, when set, is told of a request as it begins, as each target is asked, and as it ends.
	Moved func(Running)

	// Taught, when set, is called after something was learned or forgotten.
	Taught func()

	mu      sync.Mutex
	learned map[string]quirk.Learned // by target; read from the store when first asked

	runs    sync.Mutex
	running map[int64]*Running
	next    int64
	closing bool

	holds sync.Mutex
	held  map[string]hold // by "<key>/<response id>"

	rates sync.Mutex
	asked map[string][]time.Time // the last minute's requests of each key held to a rate
}

// endpoint is one path of the API. Where kind and api are the same, the endpoint generates
// text and a credential of another dialect can serve it through translation; the others
// are only ever forwarded.
type endpoint struct {
	path    string
	kind    string // whose extra JSON applies
	api     string // what a credential has to list to be sent this as it is
	dialect string // the shape of its errors, and of its stream when it has one
}

var endpoints = []endpoint{
	{"/chat/completions", "chat", dialect.Chat, dialect.Chat},
	{"/responses", "responses", dialect.Responses, dialect.Responses},
	{"/responses/compact", "compact", dialect.Responses, dialect.Responses},
	{"/messages", "messages", dialect.Messages, dialect.Messages},
	{"/messages/count_tokens", "count_tokens", dialect.Messages, dialect.Messages},
	{"/completions", "completions", dialect.Completions, dialect.Chat},
	{"/embeddings", "embeddings", dialect.Chat, dialect.Chat},
	{"/images/generations", "images", dialect.Chat, dialect.Chat},
	{"/images/edits", "images", dialect.Chat, dialect.Chat},
	{"/audio/speech", "audio", dialect.Chat, dialect.Chat},
	{"/audio/transcriptions", "audio", dialect.Chat, dialect.Chat},
	{"/audio/translations", "audio", dialect.Chat, dialect.Chat},
}

// Routes registers the API on mux, and pages for what is not of it. A tool adds its path to
// whatever base URL it was given: with /v1 at its end or without, or with the whole path of an
// endpoint. So an endpoint is known by how the address ends. A browser that opens /models, the
// one path the API shares with the admin UI, gets its page.
func (s *Server) Routes(mux *http.ServeMux, pages http.Handler) {
	for _, prefix := range []string{"", "/v1", "/v1/v1", "/api/v1"} {
		models := http.HandlerFunc(s.models)
		if prefix == "" {
			models = func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.Header.Get("Accept"), "text/html") {
					pages.ServeHTTP(w, r)
					return
				}

				s.models(w, r)
			}
		}

		mux.Handle("GET "+prefix+"/models", models)
		mux.Handle("GET "+prefix+"/models/{id...}", models)
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path, isPost := strings.TrimRight(r.URL.Path, "/"), r.Method == http.MethodPost
		at := slices.IndexFunc(endpoints, func(ep endpoint) bool {
			return strings.HasSuffix(path, ep.path)
		})

		if isPost && at >= 0 {
			s.serve(endpoints[at])(w, r)
			return
		}

		if !isPost && !strings.HasPrefix(path+"/", "/v1/") {
			pages.ServeHTTP(w, r)
			return
		}

		said := "there is no " + r.Method + " " + r.URL.Path + " here"
		if path == "/v1" { // looked at in a browser, to see whether it is right
			said = "this is the base URL of gyrouter's API: it goes into your client, with your API key"
		}

		refuse(w, endpoints[0], http.StatusNotFound, "not_found_error", "", said)
	})
}

var anonymous = &config.Key{ID: "anonymous", Name: "anonymous", Enabled: true}

// secret is the API key a request carries. Both headers are read on every endpoint: Anthropic
// clients send the second. Some send the key in the first by itself.
func secret(r *http.Request) string {
	auth := r.Header.Get("Authorization")

	scheme, bearer, hasScheme := strings.Cut(auth, " ")
	if hasScheme && strings.EqualFold(scheme, "Bearer") {
		return bearer
	}

	if auth != "" && !hasScheme {
		return auth
	}

	return r.Header.Get("x-api-key")
}

// key finds the key a request was made with, or nil when it has no right to be here.
func key(r *http.Request, cfg *config.Config) *config.Key {
	sent := secret(r)
	if sent == "" {
		// Not for the pages a browser on this machine has open, whosever they are.
		isPage := http.NewCrossOriginProtection().Check(r) != nil

		if !cfg.Settings.RequireKey && Local(r) && !isPage {
			return anonymous
		}

		return nil
	}

	k := cfg.Key(sent)
	if k == nil || !k.Enabled {
		return nil
	}

	return k
}

// Local reports whether a request comes from this machine. One that a reverse proxy passed
// on arrives from the proxy's address, which says nothing about where it began. A header that is
// there but empty counts: the client may have sent it, with the proxy's own after it.
func Local(r *http.Request) bool {
	if r.Header["X-Forwarded-For"] != nil || r.Header["Forwarded"] != nil {
		return false
	}

	from, err := netip.ParseAddrPort(r.RemoteAddr)

	return err == nil && from.Addr().Unmap().IsLoopback()
}

// Client is the address a request came from. A proxy on this machine or a private network —
// Coolify's Traefik, a Docker host — names it in X-Forwarded-For, read from the right past
// the proxies; a public address is taken as the client, whatever it forwards.
func Client(r *http.Request) string {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	addr := from.Addr().Unmap()
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")

	for _, hop := range slices.Backward(hops) {
		if !addr.IsLoopback() && !addr.IsPrivate() {
			break
		}

		next, err := netip.ParseAddr(strings.TrimSpace(hop))
		if err != nil {
			break
		}

		addr = next.Unmap()
	}

	return addr.String()
}

func refuse(w http.ResponseWriter, ep endpoint, status int, kind, code, message string) {
	e := dialect.Error{Type: kind, Code: code, Message: message}
	dialect.WriteError(w, ep.dialect, status, e)
}

const keyOff = "this API key is turned off"

// unauthorized tells apart what is mended in the client and what in the admin.
func unauthorized(w http.ResponseWriter, r *http.Request, ep endpoint, cfg *config.Config) {
	message := "there is no such API key here: it takes one from gyrouter's own Endpoint page"

	switch sent := secret(r); {
	case sent == "":
		message = "no API key was sent: it goes in Authorization: Bearer, or in x-api-key"
	case cfg.Key(sent) != nil:
		message = keyOff
	}

	// Without it Claude Code tries again for minutes, and says nothing meanwhile.
	w.Header().Set("x-should-retry", "false")
	refuse(w, ep, http.StatusUnauthorized, "authentication_error", "invalid_api_key", message)
}

// noModel is what a client is told of a model that does not exist and of one its key may not
// use alike, so a key cannot probe the catalogue. It names what was perhaps meant.
func noModel(cfg *config.Config, k *config.Key, id string) *route.Failure {
	hint := "GET /v1/models lists those there are"
	base, _ := effort.Named(id)

	if near := similar(cfg, k, base); len(near) > 0 {
		hint = "did you mean " + strings.Join(near, " or ") + "?"
	}

	return &route.Failure{Class: route.Request, Status: http.StatusNotFound, Error: dialect.Error{
		Type: "not_found_error", Code: "model_not_found",
		Message: "the model " + id + " does not exist; " + hint,
	}}
}

// marks are what a model's name is easily written without, or with another of.
var marks = strings.NewReplacer("/", "", "-", "", "_", "", ".", "", " ", "")

// similar finds up to three models, the nearest first: those whose id has in it what was asked
// for, whose name that goes on from, as with a date, or that are a slip or two of the keys away.
// The case, the folder and the marks do not matter.
func similar(cfg *config.Config, k *config.Key, id string) []string {
	type match struct {
		id    string
		edits int
	}

	bare := func(id string) string { return marks.Replace(strings.ToLower(id)) }

	var near []match
	asked := bare(path.Base(id))
	slips := min(len(asked)/5, 2)

	for _, m := range cfg.Models {
		if m.Hidden || !k.Allows(m.ID) {
			continue
		}

		name := bare(path.Base(m.ID))
		apart := max(len(name)-len(asked), len(asked)-len(name))

		if !strings.Contains(bare(m.ID), asked) && !strings.HasPrefix(asked, name) {
			if apart > slips {
				continue
			}

			if apart = edits(asked, name); apart > slips {
				continue
			}
		}

		near = append(near, match{m.ID, apart})
	}

	slices.SortStableFunc(near, func(a, b match) int { return a.edits - b.edits })

	var ids []string
	for _, m := range near[:min(len(near), 3)] {
		ids = append(ids, m.id)
	}

	return ids
}

// edits counts the letters to add, drop or change to make one name of the other.
func edits(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}

	for i := range len(a) {
		corner := row[0]
		row[0] = i + 1

		for j := range len(b) {
			change := corner
			if a[i] != b[j] {
				change++
			}

			corner = row[j+1]
			row[j+1] = min(change, corner+1, row[j]+1)
		}
	}

	return row[len(b)]
}
