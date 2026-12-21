package tailnet

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"testing"

	"tailscale.com/ipn"
)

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
