package netproxy

import (
	"errors"
	"net"
	"net/url"
	"strings"
	"testing"
)

// B-04/B-05 (the account-risk audit): a proxy that can't be reached is
// said as that, never as a signed-out account; a probe answers from a
// cache, and a direct choice probes nothing.
func TestProxyReachable(t *testing.T) {
	ResetProxyProbe()
	t.Cleanup(ResetProxyProbe)

	// no proxy: nothing to probe
	if err := ProxyReachable(nil); err != nil {
		t.Fatalf("direct: %v", err)
	}

	// a closed port: unreachable, and the error names the proxy, redacted
	u, err := url.Parse("socks5://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	first := ProxyReachable(u)
	if first == nil {
		t.Fatal("a closed proxy probed reachable")
	}
	if !strings.Contains(first.Error(), "can't be reached") {
		t.Fatalf("the probe's error: %v", first)
	}
	// the answer stands for its while: the second probe is the same error
	if second := ProxyReachable(u); second == nil || second.Error() != first.Error() {
		t.Fatalf("the second probe: %v", second)
	}

	// a listening port: reachable
	srv := listenOpen(t)
	ok, err := url.Parse("http://" + srv)
	if err != nil {
		t.Fatal(err)
	}
	if err := ProxyReachable(ok); err != nil {
		t.Fatalf("a listening proxy: %v", err)
	}
}

// ErrProxyUnreachable tells a proxy that couldn't be reached from the
// vendor's own refusal, and from a signed-out account.
func TestErrProxyUnreachable(t *testing.T) {
	for s, want := range map[string]bool{
		`Post "https://x": proxyconnect tcp: dial tcp 127.0.0.1:10808: connectex: No connection could be made`: true,
		`socks connect tcp 127.0.0.1:10808->api.x:443: connectex: refused`:                                     true,
		`signed out (token refresh failed)`:                                                                    false,
		`401 Unauthorized`:                                                                                     false,
	} {
		if got := ErrProxyUnreachable(errors.New(s)); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
	if ErrProxyUnreachable(nil) {
		t.Error("nil read as a proxy failure")
	}
}

// ProxyFor resolves a provider's choice against the global one, and never
// sends an address of this computer's own network through a global proxy.
func TestProxyFor(t *testing.T) {
	if p, err := ProxyFor("direct", "https://api.example.com/v1"); p != nil || err != nil {
		t.Fatalf("direct: %v %v", p, err)
	}
	p, err := ProxyFor("socks5://127.0.0.1:10808", "https://api.example.com/v1")
	if err != nil || p == nil || p.Host != "127.0.0.1:10808" {
		t.Fatalf("its own: %v %v", p, err)
	}
	if got, err := ProxyFor("", "http://127.0.0.1:11434/v1"); got != nil || err != nil {
		t.Fatalf("a local provider through a global proxy: %v %v", got, err)
	}
}

// listenOpen is a TCP address something answers on: a listener kept open
// for the test, which a probe's connect finds.
func listenOpen(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l.Addr().String()
}
