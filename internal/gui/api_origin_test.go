package gui

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

// apiCall is one request to h for /api, from a page at host, with hdr's
// pairs and the page's cookie when cookie isn't "".
func apiCall(h http.Handler, method, target, host, cookie string, hdr ...string) *httptest.ResponseRecorder {
	return apiCallAt(h, method, target, host, cookie, false, hdr...)
}

// apiCallAt is apiCall with TLS when tls is true: a request that came over
// HTTPS directly, not through a proxy.
func apiCallAt(h http.Handler, method, target, host, cookie string, overTLS bool, hdr ...string) *httptest.ResponseRecorder {
	var body *strings.Reader
	if method == http.MethodPost {
		body = strings.NewReader(`{"name":"same-origin"}`)
	} else {
		body = strings.NewReader("")
	}
	r := httptest.NewRequest(method, target, body)
	r.Host = host
	r.RemoteAddr = "127.0.0.1:50000"
	if overTLS {
		r.TLS = &tls.ConnectionState{}
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: "magpie_web_3430", Value: cookie})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// The desktop window's /api is open to its own calls: those carry no
// Origin (a GET), or its own transport's (a fetch on wails://, or
// http://wails.localhost on Windows), and no other page can name that.
func TestAPIDesktopWindowCalls(t *testing.T) {
	sandboxHome(t)
	t.Setenv("MAGPIE_WEB_URL", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	h := ownWindow(Handler(nil, nil))
	// Wails' own base URLs (internal/assetserver/assetserver_<os>.go):
	// wails://localhost on macOS and Linux, http://wails.localhost on Windows.
	scheme, host := "wails", "localhost"
	if runtime.GOOS == "windows" {
		scheme, host = "http", "wails.localhost"
	}
	for _, c := range []struct {
		name string
		hdr  []string
	}{
		{"a read with no Origin", nil},
		{"a fetch from its own page", []string{"Origin", scheme + "://" + host, "Sec-Fetch-Site", "same-origin"}},
		{"a navigation", []string{"Sec-Fetch-Site", "none", "Sec-Fetch-Dest", "document"}},
	} {
		if w := apiCall(h, http.MethodGet, "/api/plugin-pages", host, "", c.hdr...); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
	// a write from its own page names that Origin too
	if w := apiCall(h, http.MethodPost, "/api/whatsnew/seen", host, "", "Origin", scheme+"://"+host, "Sec-Fetch-Site", "same-origin"); w.Code != http.StatusNoContent {
		t.Errorf("a write from the window's own page: %d %s", w.Code, w.Body)
	}
	// and a page's Origin isn't the window's, whatever it tells the Host
	if w := apiCall(h, http.MethodGet, "/api/plugin-pages", host, "", "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Errorf("the desktop window answered another page: %d", w.Code)
	}
}

// The page's own origin passes an ordinary browser's fetch; another
// origin on this computer's other port (same-site) is turned away, though
// the browser would send magpie web's cookie with it, and so is another
// site's, a sandboxed frame's (Origin: null) and a navigation with no
// Origin. A request with none of the browser's marks, as the desktop
// window's has, passes.
func TestAPISameOriginOnly(t *testing.T) {
	sandboxHome(t)
	t.Setenv("MAGPIE_WEB_URL", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	const host = "127.0.0.1:3430"
	srv := Handler(nil, nil)
	for _, c := range []struct {
		name, method, target, host string
		hdr                        []string
		want                       int
	}{
		{"same origin", "GET", "/api/plugin-pages", "", []string{"Origin", "http://" + host, "Sec-Fetch-Site", "same-origin"}, http.StatusOK},
		{"same origin, the scheme's case", "GET", "/api/plugin-pages", "", []string{"Origin", "HTTP://127.0.0.1:3430", "Sec-Fetch-Site", "same-origin"}, http.StatusOK},
		{"same origin, TLS", "GET", "/api/plugin-pages", "", []string{"Origin", "https://" + host, "Sec-Fetch-Site", "same-origin"}, http.StatusOK},
		{"same origin, TLS ended by a proxy", "GET", "/api/plugin-pages", "", []string{"Origin", "https://" + host, "Sec-Fetch-Site", "same-origin", "X-Forwarded-Proto", "https"}, http.StatusOK},
		{"same origin, no marks", "GET", "/api/plugin-pages", "", nil, http.StatusOK},
		{"same origin, a navigation", "GET", "/api/plugin-pages", "", []string{"Sec-Fetch-Site", "none", "Sec-Fetch-Dest", "document"}, http.StatusOK},
		{"same origin, IPv6", "GET", "/api/plugin-pages", "[::1]:3430", []string{"Origin", "http://[::1]:3430", "Sec-Fetch-Site", "same-origin"}, http.StatusOK},
		{"same origin, the default port left out", "GET", "/api/plugin-pages", "magpie.example.com", []string{"Origin", "https://magpie.example.com", "Sec-Fetch-Site", "same-origin", "X-Forwarded-Proto", "https"}, http.StatusOK},
		{"a proxy that rewrote Host, X-Forwarded-Host", "GET", "/api/plugin-pages", "", []string{"Origin", "https://magpie.example.com", "Sec-Fetch-Site", "same-origin", "X-Forwarded-Host", "magpie.example.com", "X-Forwarded-Proto", "https"}, http.StatusOK},
		{"a proxy that rewrote Host, Forwarded", "GET", "/api/plugin-pages", "", []string{"Origin", "https://magpie.example.com", "Sec-Fetch-Site", "same-origin", "Forwarded", "for=203.0.113.9;host=magpie.example.com;proto=https"}, http.StatusOK},
		{"a proxy that rewrote Host, Cf-Visitor", "GET", "/api/plugin-pages", "", []string{"Origin", "https://magpie.example.com", "Sec-Fetch-Site", "same-origin", "X-Forwarded-Host", "magpie.example.com", "Cf-Visitor", `{"scheme":"https"}`}, http.StatusOK},
		{"a proxy's other host is not the page's", "GET", "/api/plugin-pages", "", []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "same-origin", "X-Forwarded-Host", "magpie.example.com", "X-Forwarded-Proto", "https"}, http.StatusForbidden},
		{"same-site, another port", "GET", "/api/plugin-pages", "", []string{"Origin", "http://127.0.0.1:8080", "Sec-Fetch-Site", "same-site"}, http.StatusForbidden},
		{"same-site, another port, a write", "POST", "/api/caller-keys/add-key", "", []string{"Origin", "http://127.0.0.1:8080", "Sec-Fetch-Site", "same-site"}, http.StatusForbidden},
		{"same-site, no Origin", "GET", "/api/state", "", []string{"Sec-Fetch-Site", "same-site"}, http.StatusForbidden},
		{"same-site, an update check", "GET", "/api/update?fresh=1", "", []string{"Origin", "http://127.0.0.1:8080", "Sec-Fetch-Site", "same-site"}, http.StatusForbidden},
		{"cross-site", "GET", "/api/plugin-pages", "", []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"}, http.StatusForbidden},
		{"cross-site, a plugin page's read", "GET", "/api/plugins/page?name=x", "", []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"}, http.StatusForbidden},
		{"cross-site, a navigation with no Origin", "GET", "/api/state", "", []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Dest", "document"}, http.StatusForbidden},
		{"Origin null", "POST", "/api/caller-keys/add-key", "", []string{"Origin", "null", "Sec-Fetch-Site", "cross-site"}, http.StatusForbidden},
		{"a frame", "GET", "/api/plugin-pages", "", []string{"Sec-Fetch-Site", "same-origin", "Sec-Fetch-Dest", "iframe"}, http.StatusForbidden},
		{"same host, https on an http request", "GET", "/api/plugin-pages", "", []string{"Origin", "https://127.0.0.1:3430", "X-Forwarded-Proto", "http"}, http.StatusForbidden},
	} {
		h := c.host
		if h == "" {
			h = host
		}
		if w := apiCall(srv, c.method, c.target, h, "", c.hdr...); w.Code != c.want {
			t.Errorf("%s: %d, want %d: %s", c.name, w.Code, c.want, w.Body)
		}
	}
	// a direct TLS request is https, whatever a forwarded header says
	if w := apiCallAt(srv, http.MethodGet, "/api/plugin-pages", host, "", true, "Origin", "https://"+host, "Sec-Fetch-Site", "same-origin"); w.Code != http.StatusOK {
		t.Errorf("a direct TLS request: %d %s", w.Code, w.Body)
	}
	if w := apiCallAt(srv, http.MethodGet, "/api/plugin-pages", host, "", true, "Origin", "http://"+host, "Sec-Fetch-Site", "same-origin"); w.Code != http.StatusForbidden {
		t.Errorf("an http Origin on a direct TLS request: %d", w.Code)
	}
	// the same-origin add-key still hands the page its new key
	if w := apiCall(srv, http.MethodPost, "/api/caller-keys/add-key", host, "", "Origin", "http://"+host, "Sec-Fetch-Site", "same-origin"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"secret":"`) {
		t.Errorf("add-key from the page's own origin: %d %s", w.Code, w.Body)
	}
}

// Behind a reverse proxy that rewrites Host to its upstream's, the page's
// Origin names the public address: MAGPIE_WEB_URL (the page's own address
// there), or MAGPIE_PUBLIC_URL, is how magpie was told it.
func TestAPISameOriginPublicURL(t *testing.T) {
	sandboxHome(t)
	t.Setenv("MAGPIE_WEB_URL", "https://magpie.example.com/magpie")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	const host = "127.0.0.1:3430"
	srv := Handler(nil, nil)
	if w := apiCall(srv, http.MethodPost, "/api/caller-keys/add-key", host, "", "Origin", "https://magpie.example.com", "Sec-Fetch-Site", "same-origin", "X-Forwarded-Proto", "https"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"secret":"`) {
		t.Errorf("the page's MAGPIE_WEB_URL Origin: %d %s", w.Code, w.Body)
	}
	// the scheme written there is the one it has: an https page named on
	// http is another address
	t.Setenv("MAGPIE_WEB_URL", "http://magpie.example.com")
	if w := apiCall(srv, http.MethodGet, "/api/plugin-pages", host, "", "Origin", "https://magpie.example.com", "Sec-Fetch-Site", "same-origin", "X-Forwarded-Proto", "https"); w.Code != http.StatusForbidden {
		t.Errorf("an https Origin for an http MAGPIE_WEB_URL: %d", w.Code)
	}
	// MAGPIE_PUBLIC_URL is the other address the docs name
	t.Setenv("MAGPIE_WEB_URL", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "https://public.example.com")
	if w := apiCall(srv, http.MethodPost, "/api/caller-keys/add-key", host, "", "Origin", "https://public.example.com", "Sec-Fetch-Site", "same-origin", "X-Forwarded-Proto", "https"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"secret":"`) {
		t.Errorf("the page's MAGPIE_PUBLIC_URL Origin: %d %s", w.Code, w.Body)
	}
	if w := apiCall(srv, http.MethodPost, "/api/caller-keys/add-key", host, "", "Origin", "https://other.example.com", "Sec-Fetch-Site", "same-origin", "X-Forwarded-Proto", "https"); w.Code != http.StatusForbidden {
		t.Errorf("another site named by nothing: %d", w.Code)
	}
}

// magpie web's cookie is no way round the same-origin check: the browser
// sends it to another port on this host too (a cookie is per host), and
// that page's request is turned away before the route runs.
func TestWebAPITurnsAwayAnotherPort(t *testing.T) {
	sandboxHome(t)
	t.Setenv("MAGPIE_WEB_URL", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	const host = "127.0.0.1:3430"
	// the app's own page is webServed: onePort, the allow list, the key and
	// the page's guard, as appPageServer serves it
	srv := webServed("3430", "the-key", 0, Handler(nil, nil))
	if w := apiCall(srv, http.MethodGet, "/api/plugin-pages", host, "the-key", "Origin", "http://"+host, "Sec-Fetch-Site", "same-origin"); w.Code != http.StatusOK {
		t.Fatalf("the page's own origin with its cookie: %d %s", w.Code, w.Body)
	}
	for _, c := range []struct {
		name string
		hdr  []string
	}{
		{"another port's fetch", []string{"Origin", "http://127.0.0.1:8080", "Sec-Fetch-Site", "same-site"}},
		{"another port's image", []string{"Sec-Fetch-Site", "same-site", "Sec-Fetch-Dest", "image"}},
		{"another site's form", []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"}},
	} {
		if w := apiCall(srv, http.MethodPost, "/api/caller-keys/add-key", host, "the-key", c.hdr...); w.Code != http.StatusForbidden {
			t.Errorf("%s with the cookie: %d, want 403: %s", c.name, w.Code, w.Body)
		}
	}
}
