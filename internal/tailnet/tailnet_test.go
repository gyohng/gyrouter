package tailnet

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"tailscale.com/ipn"
	"tailscale.com/net/netns"
	"tailscale.com/tailcfg"
	"tailscale.com/tstest/integration/testcontrol"
	"tailscale.com/types/logger"
)

func TestKept(t *testing.T) {
	dir := t.TempDir()

	for _, tt := range []struct {
		dir  string
		want Status
	}{
		{dir, Status{State: "off", Kept: true}},
		{dir + "/none", Status{State: "off"}},
	} {
		if got := (&Node{Dir: tt.dir}).Status(); got != tt.want {
			t.Errorf("%s: %+v, want %+v", tt.dir, got, tt.want)
		}
	}
}

// A key in TS_AUTHKEY that is not taken is told from a control server that is not there.
func TestNoLogin(t *testing.T) {
	netns.SetEnabled(false)
	defer netns.SetEnabled(true)

	control := httptest.NewServer(&testcontrol.Server{
		RequireAuthKey: "good", DERPMap: new(tailcfg.DERPMap), Logf: logger.Discard,
	})
	defer control.Close()

	t.Setenv("TS_AUTHKEY", "bad")

	for _, tt := range []struct {
		url  string
		want Status
	}{
		{control.URL, Status{State: "error", Error: "Tailscale refused the login: invalid authkey"}},
		{"http://127.0.0.1:9", Status{State: "offline"}},
	} {
		t.Setenv("TS_CONTROL_URL", tt.url)

		told := make(chan Status, 99)
		n := &Node{Dir: t.TempDir(), Changed: func(s Status) { told <- s }}
		n.Start("gyrouter", false)

		deadline := time.After(20 * time.Second)
		for s := (Status{}); s != tt.want; {
			select {
			case s = <-told:
			case <-deadline:
				t.Fatalf("%s: it ends as %+v, not %+v", tt.url, s, tt.want)
			}
		}

		n.Stop()
	}
}

func TestIsPeer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	near := make(chan bool, 1)
	n := &Node{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		near <- IsPeer(r)
	})}
	go n.answer(ln)

	res, err := http.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	if !<-near {
		t.Error("a machine of the tailnet is not known for one")
	}
}

// relay is a listener whose connections come by Funnel.
type relay struct {
	net.Listener
	src netip.AddrPort
}

func (r relay) Accept() (net.Conn, error) {
	c, err := r.Listener.Accept()
	if err != nil {
		return nil, err
	}

	return &ipn.FunnelConn{Conn: c, Src: r.src}, nil
}

// What comes by Funnel is not taken for the tailnet, however many requests share a connection.
func TestFunnelOverHTTP2(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	like := httptest.NewTLSServer(nil)
	defer like.Close()

	conf := secured(func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		return &like.TLS.Certificates[0], nil
	})
	src := netip.MustParseAddrPort("203.0.113.7:51000")
	secure := tls.NewListener(relay{ln, src}, conf)
	defer secure.Close()

	n := &Node{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || IsPeer(r) || r.RemoteAddr != src.String() {
			t.Errorf("%s from %s, a peer: %v", r.Proto, r.RemoteAddr, IsPeer(r))
		}
	})}
	go n.answer(secure)

	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
		ForceAttemptHTTP2: true,
	}}
	defer client.CloseIdleConnections()

	for range 2 {
		res, err := client.Get("https://" + ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
}

func TestFunnelSource(t *testing.T) {
	relayed, _ := net.Pipe()
	src := netip.MustParseAddrPort("203.0.113.7:51000")

	funneled := tls.Server(&ipn.FunnelConn{Conn: relayed, Src: src}, &tls.Config{})
	if got := funnelSource(t.Context(), funneled).Value(sourceKey{}); got != src {
		t.Errorf("a Funnel connection: %v, want %v", got, src)
	}

	direct := tls.Server(relayed, &tls.Config{})
	if got := funnelSource(t.Context(), direct).Value(sourceKey{}); got != nil {
		t.Errorf("a tailnet connection: %v, want none", got)
	}
}
