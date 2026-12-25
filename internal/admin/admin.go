// Package admin is the API behind the admin UI: the config, what the router is doing, the
// log and its sums — all of it behind a session.
package admin

import (
	"compress/gzip"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/proxy"
	"github.com/gyohng/gyrouter/internal/quota"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/store"
	"github.com/gyohng/gyrouter/internal/tailnet"
	"github.com/gyohng/gyrouter/internal/upstream"
)

type Server struct {
	Config    *config.File
	Router    *route.Router
	Store     *store.Store
	Proxy     *proxy.Server
	Quota     *quota.Reader
	Tokens    *upstream.Tokens
	Catalog   *upstream.Catalog
	Tailnet   *tailnet.Node
	Domains   []string // what built-in TLS has certificates for, kept in Dir/acme
	Listeners []Listener
	Log       *slog.Logger
	Version   string
	Dir       string // where the config and the log are kept

	Events *Events

	wrong atomic.Int32 // passwords, since the last right one
	guess sync.Mutex   // held while a password is checked
	steps []step       // that can be undone, the last one last; for the config's writers, one at a time
}

// Listener is an address the process answers on, and what it serves there.
type Listener struct {
	Addr   string `json:"addr"`
	Serves string `json:"serves"` // http | https | acme: the challenge and a redirect
}

// Routes registers the API on mux. Everything but signing in asks for a session.
func (s *Server) Routes(mux *http.ServeMux) {
	mux.Handle("POST /api/login", s.open(s.login))
	mux.Handle("POST /api/logout", s.open(s.logout))

	for pattern, h := range map[string]http.HandlerFunc{
		"GET /api/config":     zipped(s.config),
		"PUT /api/settings":   s.settings,
		"GET /api/export":     s.export,
		"POST /api/import":    s.replace,
		"POST /api/undo/{id}": s.undo,

		"POST /api/models":           s.addModels,
		"PUT /api/models/{id...}":    s.putModel,
		"DELETE /api/models":         s.deleteModels,
		"POST /api/alias":            s.alias,
		"POST /api/assign":           s.assign,
		"POST /api/discover":         s.discover,
		"POST /api/retarget":         s.retarget,
		"POST /api/move":             s.move,
		"PUT /api/folders/{path...}": s.renameFolder,

		"GET /api/state":                     s.state,
		"GET /api/instance":                  s.instance,
		"POST /api/reset":                    s.reset,
		"POST /api/test":                     s.test,
		"GET /api/credentials/{id}/models":   zipped(s.upstreamModels),
		"GET /api/credentials/{id}/model":    s.upstreamModel,
		"GET /api/credentials/{id}/terminal": s.terminal,
		"GET /api/credentials/{id}/version":  s.version,
		"POST /api/credentials/{id}/version": s.version,
		"POST /api/credentials/{id}/signin":  s.beginSignIn,
		"GET /api/live":                      s.socket,

		"GET /api/requests":        zipped(s.requests),
		"GET /api/spent":           s.spent,
		"GET /api/used/{by}":       s.used,
		"GET /api/requests/{id}":   zipped(s.bodies),
		"DELETE /api/running/{id}": s.stop,
		"GET /api/analytics":       zipped(s.analytics),
		"GET /api/speeds":          zipped(s.speeds),
		"POST /api/price":          s.price,

		"POST /api/chat":         s.Proxy.Chat,
		"GET /api/chats":         s.chats,
		"POST /api/chats":        s.restoreChat,
		"GET /api/chats/search":  s.findChats,
		"GET /api/chats/{id}":    zipped(s.chat),
		"PUT /api/chats/{id}":    s.saveChat,
		"DELETE /api/chats/{id}": s.dropChat,

		"GET /api/quota/{id}":  s.readQuota,
		"POST /api/quota/{id}": s.readQuota,
		"POST /api/figures":    s.figures,

		"PUT /api/tailscale":        s.tailscale,
		"POST /api/tailscale/login": s.tailscaleLogin,
		"DELETE /api/tailscale":     s.forgetTailscale,
	} {
		mux.Handle(pattern, s.session(h))
	}

	lists(s, mux, "credentials", kind[config.Credential]{
		of:   func(c *config.Config) *[]config.Credential { return &c.Credentials },
		id:   func(v *config.Credential) *string { return &v.ID },
		name: func(v *config.Credential) string { return v.Name },
		drop: dropCredential,

		// A credential's tokens are the server's own: the form never saw them.
		keep: func(old, v *config.Credential) {
			if old.OAuth != nil && v.OAuth != nil {
				v.OAuth.Access, v.OAuth.Refresh, v.OAuth.Expires =
					old.OAuth.Access, old.OAuth.Refresh, old.OAuth.Expires
			}
		},
	})

	lists(s, mux, "policies", kind[config.Policy]{
		of:   func(c *config.Config) *[]config.Policy { return &c.Policies },
		id:   func(v *config.Policy) *string { return &v.ID },
		drop: dropPolicy,
	})

	// A key saved without a value is given one: how it is made, and how it is regenerated.
	value := func(v *config.Key) {
		if v.Key == "" {
			v.Key = "gy-" + config.NewSecret()
		}
	}

	lists(s, mux, "keys", kind[config.Key]{
		of:   func(c *config.Config) *[]config.Key { return &c.Keys },
		id:   func(v *config.Key) *string { return &v.ID },
		name: func(v *config.Key) string { return v.Name },

		fresh: value,
		keep:  func(_, v *config.Key) { value(v) },
	})

	lists(s, mux, "trackers", kind[config.Tracker]{
		of: func(c *config.Config) *[]config.Tracker { return &c.Trackers },
		id: func(v *config.Tracker) *string { return &v.ID },
	})
}

// open lets a request through that needs no session, but not one that another site's page has the
// browser send. A page on another port of the same host is one too, and comes with the cookie.
func (s *Server) open(next http.HandlerFunc) http.Handler {
	return s.Private(http.NewCrossOriginProtection().Handler(next))
}

// Private keeps a handler to this machine and the tailnet while the settings say the admin UI
// is private. Everyone else is told there is nothing here.
func (s *Server) Private(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Config.Snapshot().Settings.PrivateAdmin && !isNear(r) {
			http.NotFound(w, r)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func lockout() error {
	from := "this machine or your tailnet"
	if inDocker() { // to which the machine it runs on is another one
		from = "your tailnet"
	}

	return fmt.Errorf("a private admin UI would lock you out here: turn it on from %s", from)
}

func isNear(r *http.Request) bool {
	return proxy.Local(r) || tailnet.IsPeer(r)
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.MarshalWrite(w, v, jsontext.AllowInvalidUTF8(true)) // a kept body is cut at any byte
}

// zipped compresses what a handler answers with, for those that may answer with megabytes.
func zipped(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Accept-Encoding")

		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next(w, r)
			return
		}

		w.Header().Set("Content-Encoding", "gzip")

		z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed) // fails only on a bad level
		defer z.Close()

		next(zipWriter{w, z}, r)
	}
}

type zipWriter struct {
	http.ResponseWriter
	z io.Writer
}

func (w zipWriter) Write(b []byte) (int, error) { return w.z.Write(b) }

// refuse answers with a problem in words the form can show as they are.
func refuse(w http.ResponseWriter, status int, err error) {
	reply(w, status, map[string]string{"error": err.Error()})
}

// read decodes the body into v, and answers for it when it cannot.
func read(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, 8<<20), v)
	if err != nil {
		refuse(w, http.StatusBadRequest, err)
	}

	return err == nil
}
