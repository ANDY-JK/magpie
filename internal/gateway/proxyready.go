package gateway

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
)

// A candidate whose proxy can't be reached is left out before it is
// tried: an account signed in from one address, or a vendor that only
// answers one region's, must not be asked from another. magpie has no
// direct fallback (there never was; see netproxy), so the only safe
// answer is not to call at all. The Routing trace says ProxyDown on the
// row, and the row's account list says why it wasn't tried — the user
// starts the proxy, nothing signs in again.
func proxyReadyFilter(cands []candidate, pl planned, from provider.Protocol) ([]candidate, planned) {
	if len(cands) == 0 || len(pl.order) != len(cands) {
		return cands, pl
	}
	ready := make([]candidate, 0, len(cands))
	left := make([]Weighed, 0)
	for i, c := range cands {
		u := proxyOf(c, from)
		if err := netproxy.ProxyReachable(u); err != nil {
			w := pl.order[i]
			w.ProxyDown = true
			left = append(left, w)
			continue
		}
		ready = append(ready, c)
	}
	if len(left) == 0 {
		return cands, pl
	}
	// rebuild pl.order from the candidates kept, preserving their rows; none
	// kept leaves it empty, and the caller answers 503 rather than call
	kept := make([]Weighed, 0, len(ready))
	for _, c := range ready {
		for i, o := range cands {
			if o.rest == c.rest && o.model == c.model && o.p.ID == c.p.ID {
				kept = append(kept, pl.order[i])
				break
			}
		}
	}
	pl.order = kept
	pl.left = append(pl.left, left...)
	return ready, pl
}

// proxyClosedBeforeAnswer says a try that failed with the connection
// closed before any answer (Go's EOF after the request went out) was the
// proxy's, not the vendor's: the candidate goes through a proxy, and that
// proxy can't be reached now. A vendor's own EOF leaves the proxy
// reachable, or there is none. A proxy that took the connection and then
// died with its own upstream is not told apart here — its port still
// answers — but one that died outright is, and the chain stops instead of
// asking every member through it.
func proxyClosedBeforeAnswer(c candidate, status int, body []byte, from provider.Protocol) bool {
	if status != http.StatusBadGateway || !closedBeforeAnswer(body) {
		return false
	}
	u := proxyOf(c, from)
	if u == nil {
		return false
	}
	return netproxy.ProxyReachable(u) != nil
}

// closedBeforeAnswer is Go's word that the connection ended before the
// response began: `Post "…": EOF`, or `unexpected EOF` in a body read.
func closedBeforeAnswer(body []byte) bool {
	s := strings.TrimSpace(string(body))
	return strings.HasSuffix(s, ": EOF") || strings.HasSuffix(s, ": unexpected EOF")
}

// proxyOf is the proxy a candidate's request would go through. A
// provider with its own choice (or an account's own) is judged by that;
// one following the global proxy is judged by what the global resolves
// to for a public address. A provider on this computer's own network
// goes direct and is never held by a dead proxy.
func proxyOf(c candidate, from provider.Protocol) *url.URL {
	choice := c.p.ProxyChoice()
	base := c.p.Base(from)
	if base == "" {
		for _, p := range c.p.Speaks() {
			if base = c.p.Base(p); base != "" {
				break
			}
		}
	}
	u, err := netproxy.ProxyFor(choice, base)
	if err != nil {
		return nil
	}
	return u
}
