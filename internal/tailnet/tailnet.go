// Package tailnet puts gyrouter on a tailnet as a node of its own, approved by a person who
// opens a link, and serves the same handler there.
package tailnet

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tailscale.com/envknob"
	"tailscale.com/health"
	"tailscale.com/ipn"
	"tailscale.com/logtail"
	"tailscale.com/tsconst"
	"tailscale.com/tsnet"
	"tailscale.com/types/logger"
)

// Status is the node as the admin UI sees it.
type Status struct {
	State  string `json:"state"`           // off | starting | login | offline | approval | running | error
	Name   string `json:"name,omitzero"`   // its MagicDNS name, once running
	IP     string `json:"ip,omitzero"`     // its IPv4 address on the tailnet
	URL    string `json:"url,omitzero"`    // where to approve it, while it waits to be
	HTTPS  bool   `json:"https,omitzero"`  // the tailnet issues it certificates
	Funnel bool   `json:"funnel,omitzero"` // it answers on the public internet too
	Error  string `json:"error,omitzero"`  // why it is not running, or why HTTPS is not
	Kept   bool   `json:"kept,omitzero"`   // off, it has an identity to come back with
}

// Node is the one node. The zero value, with its fields set, is off.
type Node struct {
	Dir     string // its identity
	Handler http.Handler
	Changed func(Status)
	Log     *slog.Logger

	turning sync.Mutex // one start, stop or forget at a time

	mu     sync.Mutex // guards what follows
	status Status
	srv    *tsnet.Server
	cancel context.CancelFunc
	done   chan struct{} // closed when the watcher has ended
}

func init() {
	// Tailscale's support log upload is off, as with tailscaled --no-logs-no-support.
	envknob.SetNoLogsNoSupport()
	logtail.Disable() // tsnet's own logtail does not consult the knob
}

// Status is where the node is now.
func (n *Node) Status() Status {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.status == (Status{}) {
		return n.off()
	}

	return n.status
}

func (n *Node) off() Status {
	_, err := os.Stat(n.Dir)
	return Status{State: "off", Kept: err == nil}
}

// Cert is the certificate the tailnet issued the node, in PEM; nil while it serves no HTTPS.
func (n *Node) Cert(ctx context.Context) ([]byte, error) {
	n.mu.Lock()
	srv, s := n.srv, n.status
	n.mu.Unlock()

	if srv == nil || !s.HTTPS {
		return nil, nil
	}

	lc, err := srv.LocalClient()
	if err != nil {
		return nil, err
	}

	cert, _, err := lc.CertPair(ctx, s.Name)
	return cert, err
}

func (n *Node) set(s Status) {
	n.mu.Lock()
	changed := s != n.status
	n.status = s
	n.mu.Unlock()

	if changed {
		n.Changed(s)
	}
}

// Start brings the node up under a hostname, in place of whatever ran before. Funnel puts it
// on the public internet as well, where the tailnet allows it.
func (n *Node) Start(hostname string, funnel bool) {
	n.turning.Lock()
	defer n.turning.Unlock()

	n.stop()
	n.set(Status{State: "starting"})

	srv := &tsnet.Server{Dir: n.Dir, Hostname: hostname, UserLogf: logger.Discard}
	if err := srv.Start(); err != nil {
		srv.Close()
		n.set(Status{State: "error", Error: err.Error()})

		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	n.mu.Lock()
	n.srv, n.cancel, n.done = srv, cancel, done
	n.mu.Unlock()

	go func() {
		defer close(done)
		n.watch(ctx, srv, funnel)
	}()
}

// Stop takes the node off the tailnet. Its identity stays, so it comes back as itself.
func (n *Node) Stop() {
	n.turning.Lock()
	defer n.turning.Unlock()

	n.stop()
}

func (n *Node) stop() {
	n.mu.Lock()
	srv, cancel, done := n.srv, n.cancel, n.done
	n.srv = nil
	n.mu.Unlock()

	if srv != nil {
		cancel()
		srv.Close() // ends the watcher's read and the listeners
		<-done
	}

	n.set(n.off())
}

// Forget logs the node out of its tailnet and deletes its identity: the next start pairs
// anew. It answers whether the tailnet heard of it; where it did not, the node is still listed there.
func (n *Node) Forget(ctx context.Context) (heard bool, err error) {
	n.turning.Lock()
	defer n.turning.Unlock()

	n.mu.Lock()
	srv := n.srv
	n.mu.Unlock()

	// A stopped node is brought up without its watcher, so the logout reaches the tailnet.
	if srv == nil {
		srv = &tsnet.Server{Dir: n.Dir, UserLogf: logger.Discard}
	}

	lc, lost := srv.LocalClient()
	if lost == nil {
		lost = lc.Logout(ctx)
	}

	if lost != nil {
		n.Log.Warn("the tailnet did not hear the logout", "err", lost)
	}

	n.stop()
	srv.Close() // where it was up only for this; it may write its state until then

	err = os.RemoveAll(n.Dir)
	n.set(n.off())

	return lost == nil, err
}

// Login asks for a fresh link to approve the node with, as the last one runs out.
func (n *Node) Login(ctx context.Context) error {
	n.mu.Lock()
	srv := n.srv
	n.mu.Unlock()

	if srv == nil {
		return errors.New("Tailscale is off")
	}

	lc, err := srv.LocalClient()
	if err != nil {
		return err
	}

	return lc.StartLoginInteractive(ctx)
}

// Dial connects to an address: through the node where a machine of its tailnet has it, by its
// full name or its IP, and as this machine does otherwise.
func (n *Node) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	n.mu.Lock()
	srv := n.srv
	n.mu.Unlock()

	if host, _, err := net.SplitHostPort(address); err == nil && srv != nil && hasPeer(ctx, srv, host) {
		ctx, cancel := context.WithTimeout(ctx, dialer.Timeout)
		defer cancel()

		return srv.Dial(ctx, network, address)
	}

	return dialer.DialContext(ctx, network, address)
}

var (
	dialer = &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}

	// The addresses tailnets hand out, though others use the first range too.
	ranges = []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48"),
	}
)

// hasPeer reports whether a host is a machine of the node's tailnet.
func hasPeer(ctx context.Context, srv *tsnet.Server, host string) bool {
	ip, err := netip.ParseAddr(host)
	isInRange := slices.ContainsFunc(ranges, func(p netip.Prefix) bool { return p.Contains(ip) })

	if err == nil && !isInRange || err != nil && !strings.Contains(host, ".") {
		return false
	}

	lc, err := srv.LocalClient()
	if err != nil {
		return false
	}

	st, err := lc.Status(ctx)
	if err != nil || st.BackendState != ipn.Running.String() {
		return false
	}

	for _, peer := range st.Peer {
		name := strings.TrimSuffix(peer.DNSName, ".")
		if slices.Contains(peer.TailscaleIPs, ip) || name != "" && strings.EqualFold(name, host) {
			return true
		}
	}

	return false
}

// watch follows the node's state until it is stopped, and starts serving once it runs.
func (n *Node) watch(ctx context.Context, srv *tsnet.Server, funnel bool) {
	lc, err := srv.LocalClient()
	if err != nil {
		return
	}

	bus, err := lc.WatchIPNBus(ctx, ipn.NotifyInitialState|ipn.NotifyInitialHealthState)
	if err != nil {
		return
	}
	defer bus.Close()

	var (
		cannotLogIn bool
		refusal     string  // what the control server had against logging in
		serving     *Status // what serving found out about HTTPS, once it has started
	)

	for {
		note, err := bus.Next()
		if err != nil {
			return
		}

		if note.Health != nil {
			w, ok := note.Health.Warnings[tsconst.HealthWarnableLoginState]
			cannotLogIn = ok && w.Args[health.ArgError] != ""
		}

		if note.ErrMessage != nil {
			refusal = *note.ErrMessage
		}

		st, err := lc.StatusWithoutPeers(ctx)
		if err != nil {
			continue
		}

		s := Status{State: strings.ToLower(st.BackendState)}

		switch st.BackendState {
		case "NoState", "Starting":
			s.State = "starting"
		case "NeedsLogin":
			s.State, s.URL = "login", st.AuthURL

			// No link, because the control server is out of reach, usually for want of internet,
			// or because it refused the key in TS_AUTHKEY.
			switch {
			case s.URL != "":
				refusal = ""
			case refusal != "":
				s.State, s.Error = "error", "Tailscale refused the login: "+refusal
			case cannotLogIn:
				s.State = "offline"
			}

			// Its key has expired. A link is asked for by itself only as the node starts.
			if s.URL == "" && st.HaveNodeKey && n.Status().State == "running" {
				lc.StartLoginInteractive(ctx)
			}
		case "NeedsMachineAuth":
			s.State = "approval"
		case "Running":
			s.State, refusal = "running", ""

			if st.Self != nil {
				s.Name = strings.TrimSuffix(st.Self.DNSName, ".")
			}

			if i := slices.IndexFunc(st.TailscaleIPs, netip.Addr.Is4); i >= 0 {
				s.IP = st.TailscaleIPs[i].String()
			}

			if serving == nil {
				serving = n.serve(srv, funnel)
			}

			s.HTTPS, s.Funnel, s.Error = serving.HTTPS, serving.Funnel, serving.Error
		}

		if ctx.Err() == nil {
			n.set(s)
		}
	}
}

// serve answers on the tailnet: plain HTTP on 80 always, HTTPS on 443 where the tailnet
// issues certificates, and that same 443 on the internet with Funnel. What could not be had
// comes back in words.
func (n *Node) serve(srv *tsnet.Server, funnel bool) *Status {
	plain, err := srv.Listen("tcp", ":80")
	if err != nil {
		return &Status{Error: err.Error()}
	}

	var isCertified atomic.Bool
	go n.answer(plain, &isCertified)

	lc, err := srv.LocalClient()
	if err != nil {
		return &Status{Error: err.Error()}
	}

	conf := secured(lc.GetCertificate)

	var (
		s      Status
		secure net.Listener
	)

	if funnel {
		secure, err = srv.ListenFunnel("tcp", ":443", tsnet.FunnelTLSConfig(conf))
		if err != nil {
			s.Error = "Funnel: " + err.Error()
		}

		s.Funnel = err == nil
	}

	if secure == nil {
		secure, err = listenTLS(srv, conf)
		if err != nil {
			s.Error = "HTTPS: " + err.Error() // most often why there is no Funnel either
		}
	}

	if secure != nil {
		s.HTTPS = true
		go n.answer(secure, nil)

		// Asked for now, the certificate is there before the first visitor, who would wait for it.
		go func() {
			_, _, err := lc.CertPair(context.Background(), srv.CertDomains()[0])
			isCertified.Store(err == nil)
		}()
	}

	return &s
}

// secured is what HTTPS is offered with. Left to itself, tsnet offers no HTTP/2, and a browser
// would fetch the page six files at a time.
func secured(certificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)) *tls.Config {
	return &tls.Config{GetCertificate: certificate, NextProtos: []string{"h2", "http/1.1"}}
}

func listenTLS(srv *tsnet.Server, conf *tls.Config) (net.Listener, error) {
	if len(srv.CertDomains()) == 0 {
		return nil, errors.New("MagicDNS and HTTPS have to be enabled in the Tailscale admin panel. " +
			"See https://tailscale.com/s/https")
	}

	ln, err := srv.Listen("tcp", ":443")
	if err != nil {
		return nil, err
	}

	return tls.NewListener(ln, conf), nil
}

// answer serves the handler on a listener until the node closes it. A request that came by
// Funnel arrives from the relay; it is given the address of whoever sent it instead.
func (n *Node) answer(ln net.Listener, isCertified *atomic.Bool) {
	srv := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ConnContext:       funnelSource,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if src, ok := r.Context().Value(sourceKey{}).(netip.AddrPort); ok {
				r.RemoteAddr = src.String()
			} else {
				r = r.WithContext(context.WithValue(r.Context(), peerKey{}, true))
			}

			// A browser is sent on to HTTPS once there is a certificate; an API client asks for no
			// page, and is answered as it is.
			if isCertified != nil && isCertified.Load() && isVisit(r) {
				http.Redirect(w, r, "https://"+n.Status().Name+r.URL.RequestURI(), http.StatusFound)
				return
			}

			n.Handler.ServeHTTP(w, r)
		}),
	}

	if err := srv.Serve(ln); err != nil && !errors.Is(err, net.ErrClosed) {
		n.Log.Warn("the tailnet listener stopped", "err", err)
	}
}

func isVisit(r *http.Request) bool {
	return r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html")
}

type sourceKey struct{}
type peerKey struct{}

// IsPeer reports whether a request came from a machine of the tailnet, and not by Funnel.
func IsPeer(r *http.Request) bool { return r.Context().Value(peerKey{}) != nil }

// funnelSource keeps, with a connection Funnel relayed, the address it was relayed for.
func funnelSource(ctx context.Context, c net.Conn) context.Context {
	if tc, ok := c.(*tls.Conn); ok {
		c = tc.NetConn()
	}

	if fc, ok := c.(*ipn.FunnelConn); ok {
		return context.WithValue(ctx, sourceKey{}, fc.Src)
	}

	return ctx
}
