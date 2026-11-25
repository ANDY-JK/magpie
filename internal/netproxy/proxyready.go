package netproxy

// A proxy a provider's requests go through is a special scenario: an
// account signed in from one address, or a vendor that only answers one
// region's, must not be asked from another (the account is flagged, and
// the user has no way back). magpie never falls back to direct (there is
// no such path: a request either goes through the proxy or fails), and
// this file adds the other half — knowing whether the proxy is up at all,
// so a request is not even tried while it isn't, and the failure is said
// as what it is rather than as a signed-out account.

import (
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrProxyUnreachable reports whether err is the transport failing to
// reach the proxy itself — Go's "proxyconnect tcp: …" for an HTTP one,
// "socks connect tcp …" for a SOCKS one — rather than the vendor
// answering. It is never a signed-out account, and never a reason to sign
// in again: a sign-in without the proxy would come from another address.
func ErrProxyUnreachable(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "proxyconnect ") || strings.Contains(s, "socks connect ")
}

// ProxyFor is the proxy a request for rawURL goes through, for a
// provider's own choice as With takes it: nil for "direct", the choice
// itself when it names one, else the global one (settings, the
// environment, the system) by For. An address on the user's own network
// is never sent through a global proxy (ForHost's rule), so a dead proxy
// doesn't stop a provider at home.
func ProxyFor(choice, rawURL string) (*url.URL, error) {
	switch strings.TrimSpace(choice) {
	case "direct":
		return nil, nil
	case "":
	default:
		return Parse(choice)
	}
	if strings.TrimSpace(rawURL) == "" {
		return nil, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil
	}
	if localHost(u.Hostname()) {
		return nil, nil
	}
	return For(u)
}

// localHost is a name or address of this computer or its own network, as
// ForHost takes one: it is reached as it is, whatever proxy is set.
func localHost(host string) bool {
	if host == "" || host == "localhost" {
		return host != ""
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

// proxyProbe keeps the last answer for each proxy address: a probe is a
// TCP connect, and the request path asks it for every try.
var proxyProbe struct {
	sync.Mutex
	at    map[string]probeAt
	every time.Duration
}

type probeAt struct {
	at  time.Time
	err error
}

// ProxyProbeEvery is how long a proxy's answer stands: a proxy started or
// stopped is seen within this.
var ProxyProbeEvery = 15 * time.Second

// ProxyReachable probes u, a proxy address, with a TCP connect — no
// protocol handshake: a SOCKS or HTTP proxy that takes the connection is
// there, and one that doesn't is the user's to start — and says why when
// it isn't. nil for no proxy (direct, or a host this computer reaches as
// it is).
func ProxyReachable(u *url.URL) error {
	if u == nil || u.Host == "" {
		return nil
	}
	addr := probeAddr(u)
	proxyProbe.Lock()
	if proxyProbe.at != nil {
		if p, ok := proxyProbe.at[addr]; ok && time.Since(p.at) < ProxyProbeEvery {
			proxyProbe.Unlock()
			return p.err
		}
	}
	proxyProbe.Unlock()
	conn, err := net.DialTimeout("tcp", addr, 1500*time.Millisecond)
	if err == nil {
		conn.Close()
	}
	if err != nil {
		err = errors.New("the proxy " + Redact(u.String()) + " can't be reached: " + err.Error())
	}
	proxyProbe.Lock()
	if proxyProbe.at == nil {
		proxyProbe.at = map[string]probeAt{}
	}
	proxyProbe.at[addr] = probeAt{at: time.Now(), err: err}
	proxyProbe.Unlock()
	return err
}

// probeAddr is the host:port a probe of u connects to, with the proxy
// scheme's own default port where none is written.
func probeAddr(u *url.URL) string {
	host := u.Host
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host
	}
	port := "1080"
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), port)
}

// ResetProxyProbe is a test's seam back to nothing probed: a test sets its
// own proxy environment and must not inherit an earlier probe's answer.
func ResetProxyProbe() {
	proxyProbe.Lock()
	proxyProbe.at = nil
	proxyProbe.Unlock()
}
