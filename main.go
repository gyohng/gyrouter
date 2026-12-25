// Command gyrouter is an LLM router. Clients talk to it in the API they already speak; it
// picks an upstream by model name, translates where the upstream speaks something else, and
// moves on to the next upstream when one is limited or down.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
	"golang.org/x/mod/module"

	"github.com/gyohng/gyrouter/internal/admin"
	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/proxy"
	"github.com/gyohng/gyrouter/internal/quota"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/store"
	"github.com/gyohng/gyrouter/internal/tailnet"
	"github.com/gyohng/gyrouter/internal/upstream"
	"github.com/gyohng/gyrouter/web"
)

// version is set by the build, or is what it was built from.
var version = "dev"

func main() {
	if version == "dev" {
		version = revision()
	}

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(version)
			return
		case "healthcheck":
			os.Exit(healthcheck())
		case "confine": // gyrouter as its own helper: see upstream.Confine
			fmt.Fprintln(os.Stderr, upstream.Confine(os.Args[2:]))
			os.Exit(126)
		}
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if err := run(log); err != nil {
		log.Error("gyrouter stopped", "err", err)
		os.Exit(1)
	}
}

// revision is the release this was built from, or else the last one before it with the commit:
// v1.0.0, v1.0.0-dev-9396766. Go notes both, given the repository and its tags.
func revision() string {
	info, _ := debug.ReadBuildInfo()
	release, changed, _ := strings.Cut(info.Main.Version, "+")

	if module.IsPseudoVersion(release) {
		release, _ = module.PseudoVersionBase(release)
	} else if strings.HasPrefix(release, "v") && changed == "" {
		return release
	}

	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return strings.TrimPrefix(release+"-dev-"+s.Value[:7], "-")
		}
	}

	return "dev"
}

func run(log *slog.Logger) error {
	dir := envOr("DATA_DIR", "./data")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	held, err := lock(dir)
	if err != nil {
		return err
	}
	defer held.Close()

	cfg, err := config.Open(dir)
	if err != nil {
		return err
	}

	if err := admin.Setup(cfg, log); err != nil {
		return err
	}

	events := new(admin.Events)
	cfg.Saved = events.Config

	limits := new(quota.Reader)

	kept, err := store.Open(dir, log, func(rows []store.Request) {
		events.Requests(rows)
		events.Quota(limits.News(cfg.Snapshot().Trackers))
	})
	if err != nil {
		return err
	}
	defer kept.Close()
	kept.Failing = func() { events.State("unlogged", func() any { return kept.Failure() }) }

	go sweep(kept, cfg, log)

	router := route.New()

	cooling, err := kept.Cooling()
	if err != nil {
		return err
	}

	answered, err := kept.Answered()
	if err != nil {
		return err
	}

	router.Restore(route.Asked(cfg.Snapshot(), cooling), answered)

	var keeping sync.Mutex
	router.Changed = func() {
		keeping.Lock()
		defer keeping.Unlock()

		asked := func() []route.Cooling {
			cooling, _ := router.State()
			return route.Asked(cfg.Snapshot(), cooling)
		}

		if err := kept.Cool(asked()); err != nil {
			log.Warn("keep cooling", "err", err)
		}

		events.State("cooling", func() any { return asked() })
	}

	local, err := processes(dir, cfg, log)
	if err != nil {
		return err
	}
	defer local.Stop()

	limits.Local = local

	local.Clear(cfg.Snapshot())
	go func() {
		for ; ; time.Sleep(time.Hour) {
			local.Sweep(cfg.Snapshot())
		}
	}()

	stated, err := kept.Stated()
	if err != nil {
		return err
	}
	limits.Restore(stated)

	tokens := &upstream.Tokens{Config: cfg, Log: log}
	tokens.Ended = func(credential, failure string) {
		if failure == "" {
			router.Reset(credential) // it was refused for the old sign-in
		}

		events.SignIn(credential, failure)
	}

	api := &proxy.Server{
		Config: cfg, Router: router, Store: kept, Log: log, Local: local, Tokens: tokens,
		Seen: limits.Seen, Moved: events.Running,
	}
	api.Taught = func() { events.State("learned", func() any { return api.Learned() }) }
	router.Probe = api.Probe
	domains := strings.FieldsFunc(os.Getenv("ACME_DOMAINS"), func(r rune) bool {
		return r == ',' || r == ' '
	})

	node := &tailnet.Node{Dir: filepath.Join(dir, "tailscale"), Log: log}
	node.Changed = func(tailnet.Status) { events.State("tailscale", func() any { return node.Status() }) }

	upstream.Dial = node.Dial // before anything is asked
	go tokens.Keep(context.Background())

	ui := &admin.Server{
		Config: cfg, Router: router, Store: kept, Proxy: api, Events: events, Quota: limits,
		Tokens: tokens, Tailnet: node, Domains: domains, Log: log, Version: version, Dir: dir,
		Catalog: &upstream.Catalog{URL: "https://models.dev/api.json"},
	}

	pages := ui.Private(web.Pages())

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	api.Routes(mux, pages)
	ui.Routes(mux)

	servers := listeners(mux, domains, filepath.Join(dir, "acme"))
	servers[0].RegisterOnShutdown(events.Close)

	for _, srv := range servers {
		serves := "http"
		switch {
		case srv.TLSConfig != nil:
			serves = "https"
		case srv.Handler != mux:
			serves = "acme"
		}

		ui.Listeners = append(ui.Listeners, admin.Listener{Addr: srv.Addr, Serves: serves})
	}

	failed := make(chan error, len(servers))
	for i, srv := range servers {
		go func() {
			switch {
			case srv.TLSConfig != nil:
				failed <- srv.ListenAndServeTLS("", "")
			case i == 0:
				failed <- fmt.Errorf("%w (LISTEN sets the address, as in LISTEN=:8081)", srv.ListenAndServe())
			default:
				failed <- srv.ListenAndServe()
			}
		}()
	}

	node.Handler = mux
	if ts := cfg.Snapshot().Settings.Tailscale; ts.Enabled {
		go node.Start(ts.Hostname, ts.Funnel)
	}
	defer node.Stop()

	snapshot := cfg.Snapshot()
	log.Info("gyrouter is up", "version", version, "listen", servers[0].Addr, "tls", domains,
		"data", dir, "models", len(snapshot.Models), "credentials", len(snapshot.Credentials))

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)

	select {
	case err := <-failed:
		return err
	case <-stop:
	}

	signal.Stop(stop) // a second Ctrl+C ends it at once

	running := api.Running()
	if len(running) > 0 {
		log.Info("finishing what is being answered, for 25 seconds at most; Ctrl+C again ends it now",
			"answers", len(running))
	}

	// Answers in flight get 25 seconds to finish: Coolify kills after thirty.
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	for _, srv := range servers {
		if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
	}

	// The servers know nothing of the answers over Tailscale, where new requests still come in.
	// What does not finish is stopped, for the log to have it; a CLI may take two seconds to quit.
	if n := len(running); n > 0 {
		drain(ctx, api, running[n-1].ID)
	}
	api.Close()

	last, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	drain(last, api, math.MaxInt64)

	return kept.State(limits.Stated(cfg.Snapshot().Trackers))
}

// drain waits until every request up to newest is answered, or ctx is over.
func drain(ctx context.Context, api *proxy.Server, newest int64) {
	for ctx.Err() == nil {
		running := api.Running() // the oldest first
		if len(running) == 0 || running[0].ID > newest {
			return
		}

		time.Sleep(50 * time.Millisecond)
	}
}

// processes is what runs the credentials that are a CLI, an agent or a script, with the
// sandbox this machine has.
func processes(dir string, cfg *config.File, log *slog.Logger) (*upstream.Local, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	local := &upstream.Local{Dir: dir, Log: log}
	local.OptOut = func() bool { return cfg.Snapshot().Settings.OptOut }

	local.Homes = func() []string {
		var homes []string
		for _, cr := range cfg.Snapshot().Credentials {
			if cr.Dir != "" {
				homes = append(homes, local.Home(&cr))
			}
		}

		return homes
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	local.Check(ctx)
	log.Info("sandbox", "auto", local.Sandbox, "works", local.Sandboxes)

	return local, nil
}

// listeners are the servers that answer: plain HTTP on LISTEN, and with ACME domains also
// HTTPS on 443 with certificates it gets and renews itself, and 80 for the challenge and
// a redirect. Plain HTTP then stays on loopback, so passwords do not travel in the clear.
func listeners(mux http.Handler, domains []string, cache string) []*http.Server {
	servers := []*http.Server{{Addr: envOr("LISTEN", ":8080"), Handler: mux}}

	if len(domains) > 0 {
		certs := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(domains...),
			Cache:      autocert.DirCache(cache),
			Email:      os.Getenv("ACME_EMAIL"),
			Client:     &acme.Client{DirectoryURL: os.Getenv("ACME_DIRECTORY")}, // "" is Let's Encrypt
		}

		servers[0].Addr = envOr("LISTEN", "127.0.0.1:8080")
		servers = append(servers,
			&http.Server{Addr: ":443", Handler: mux, TLSConfig: certs.TLSConfig()},
			&http.Server{Addr: ":80", Handler: certs.HTTPHandler(nil)})
	}

	for _, srv := range servers {
		srv.ReadHeaderTimeout, srv.IdleTimeout = 10*time.Second, 2*time.Minute
	}

	return servers
}

// sweep clears out of the log, each hour, what the settings no longer keep.
func sweep(kept *store.Store, cfg *config.File, log *slog.Logger) {
	for ; ; time.Sleep(time.Hour) {
		keep := cfg.Snapshot().Settings.Log

		if err := kept.Sweep(keep.Days, keep.BodyRows); err != nil {
			log.Error("the log was not swept", "err", err)
		}
	}
}

// lock takes the data directory for this process. A second instance on the same directory
// would overwrite the first one's config and fight over its Tailscale identity.
func lock(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s is in use by another gyrouter: stop that one first "+
			"(on Coolify, switch Consistent Container Names on)", dir)
	}

	return f, nil
}

// healthcheck asks the running instance for /healthz, for Docker's HEALTHCHECK: the image
// has no curl.
func healthcheck() int {
	host, port, err := net.SplitHostPort(envOr("LISTEN", ":8080"))
	if err != nil {
		return 1
	}

	if host == "" {
		host = "127.0.0.1"
	}

	client := http.Client{Timeout: 3 * time.Second}

	res, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return 1
	}
	res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return 1
	}

	return 0
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}

	return fallback
}
