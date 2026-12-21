package tailnet

import (
	"crypto/tls"
	"net"
	"net/netip"
	"testing"

	"tailscale.com/ipn"
)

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
