// Command gyrouter is an LLM router. Clients talk to it in the API they already speak; it
// picks an upstream by model name, translates where the upstream speaks something else, and
// moves on to the next upstream when one is limited or down.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gyohng/gyrouter/internal/admin"
	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/proxy"
	"github.com/gyohng/gyrouter/internal/quota"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/store"
	"github.com/gyohng/gyrouter/internal/upstream"
	"github.com/gyohng/gyrouter/web"
)

// version is set by the build.
var version = "dev"

func main() {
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

	kept, err := store.Open(dir, log, events.Request)
	if err != nil {
		return err
	}
	defer kept.Close()

	go sweep(kept, cfg, log)

	router := route.New()
	router.Changed = events.State

	local, err := processes(dir, cfg, log)
	if err != nil {
		return err
	}
	defer local.Stop()

	limits := &quota.Reader{Local: local}

	tokens := &upstream.Tokens{Config: cfg, Log: log, Ended: events.SignIn}
	go tokens.Keep(context.Background())

	api := &proxy.Server{
		Config: cfg, Router: router, Store: kept, Log: log, Local: local, Tokens: tokens,
		Seen: limits.Seen,
	}
	ui := &admin.Server{
		Config: cfg, Router: router, Store: kept, Proxy: api, Events: events, Quota: limits,
		Tokens: tokens, Log: log, Version: version, Dir: dir,
	}

	pages := ui.Private(web.Pages())

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	api.Routes(mux, pages)
	ui.Routes(mux)
	mux.Handle("/", pages)

	srv := &http.Server{
		Addr:              envOr("LISTEN", ":8080"),
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	srv.RegisterOnShutdown(events.Close)

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()

	snapshot := cfg.Snapshot()
	log.Info("gyrouter is up", "version", version, "listen", srv.Addr, "data", dir,
		"models", len(snapshot.Models), "credentials", len(snapshot.Credentials))

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)

	select {
	case err := <-failed:
		return err
	case <-stop:
	}

	// Answers in flight get thirty seconds to finish.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}

	return nil
}

// processes is what runs the credentials that are a CLI, an agent or a script, with the
// sandbox this machine has.
func processes(dir string, cfg *config.File, log *slog.Logger) (*upstream.Local, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	local := &upstream.Local{Dir: dir, Log: log}

	local.Homes = func() []string {
		var homes []string
		for _, cr := range cfg.Snapshot().Credentials {
			if cr.Dir != "" {
				homes = append(homes, cr.Dir)
			}
		}

		return homes
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	local.Check(ctx)
	log.Info("sandbox", "auto", local.Sandbox)

	return local, nil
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
		return nil, fmt.Errorf("%s is in use by another gyrouter", dir)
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
