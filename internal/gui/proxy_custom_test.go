package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// Custom proxy remembered (Zane on Discord): a proxy of the user's own,
// login and all, is kept as proxyCustom when Off ("direct") or Auto ("")
// is chosen after it, so Settings' Custom can bring it back. The page is
// shown the username and a masked password, never the password; a save
// with the mask, an empty password, or no login keeps the saved one on the
// same host, and a changed port or username doesn't drop it. A new host
// gets none of the saved password. Only the proxy sets proxyCustom: one the
// page sends is not taken, and neither Off nor Auto changes what the
// gateway's requests go through.
func TestProxyCustomRemembered(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	srv := Handler(nil, nil)
	post := func(body string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/settings", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:50000"
		srv.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	own := "socks5://n%40me:p%40ss@127.0.0.1:1080"
	// the settings state strips the login; the proxy route shows it masked
	stripped := settings.ProxyWithoutLogin(own)
	shown, login := proxyShown(own)
	if !login || !strings.Contains(shown, "n%40me:") || strings.Contains(shown, "p%40ss") {
		t.Fatalf("the proxy as shown: %q", shown)
	}
	if out := post(`{"theme":"dark","lang":"en","proxy":"` + own + `"}`); out["proxyCustom"] != stripped {
		t.Fatalf("custom saved, page told %v", out["proxyCustom"])
	}
	// a save of another choice sends the address as the page was told it:
	// the login saved stands
	post(`{"theme":"dark","lang":"en","proxy":"` + stripped + `"}`)
	if s := settings.Load(); s.Proxy != own {
		t.Fatalf("a settings save dropped the proxy's login: saved %q", s.Proxy)
	}
	for _, other := range []string{"direct", ""} {
		out := post(`{"theme":"dark","lang":"en","proxy":"` + other + `","proxyCustom":"http://page.example:1"}`)
		if s := settings.Load(); s.Proxy != other || s.ProxyCustom != own || out["proxyCustom"] != stripped {
			t.Fatalf("proxy %q: saved %q, remembered %q, page told %v", other, s.Proxy, s.ProxyCustom, out["proxyCustom"])
		}
	}
	// Custom again after Off or Auto: the page sends the shown proxy, and
	// the remembered login comes back as the one in force does.
	for _, off := range []string{"direct", ""} {
		post(`{"theme":"dark","lang":"en","proxy":"` + off + `"}`)
		out := post(`{"theme":"dark","lang":"en","proxy":"` + shown + `"}`)
		if s := settings.Load(); s.Proxy != own || s.ProxyCustom != own {
			t.Fatalf("Custom again after %q: saved %q, remembered %q", off, s.Proxy, s.ProxyCustom)
		}
		if out["proxy"] != stripped || out["proxyCustom"] != stripped {
			t.Fatalf("Custom again after %q: page told %v", off, out)
		}
	}
	// Auto again: the custom one is remembered, not in force, as the route
	// below is read
	post(`{"theme":"dark","lang":"en","proxy":""}`)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/api/settings/proxy", nil))
	var got struct {
		Proxy, ProxyCustom           string
		ProxyLogin, ProxyCustomLogin bool
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil ||
		got.ProxyCustom != shown || !got.ProxyCustomLogin || got.ProxyLogin || strings.Contains(rec.Body.String(), "p%40ss") {
		t.Fatalf("the proxy route: %d %v", rec.Code, got)
	}
	// a changed port (or no login at all sent, the page's fields empty)
	// keeps the saved login; so does a changed username
	u, _ := url.Parse(shown)
	u.Host = "127.0.0.1:1081"
	post(`{"theme":"dark","lang":"en","proxy":"` + u.String() + `"}`)
	if s := settings.Load(); !strings.Contains(s.Proxy, "n%40me:p%40ss@127.0.0.1:1081") {
		t.Fatalf("a changed port dropped the login: saved %q", s.Proxy)
	}
	u, _ = url.Parse(shown)
	u.User = url.UserPassword("new@me", proxyLoginMask)
	post(`{"theme":"dark","lang":"en","proxy":"` + u.String() + `"}`)
	if s := settings.Load(); !strings.Contains(s.Proxy, "new%40me:p%40ss@127.0.0.1:1080") {
		t.Fatalf("a changed username dropped the password: saved %q", s.Proxy)
	}
	// a new host is no place for the saved password: the page sent none for it
	u, _ = url.Parse(shown)
	u.Host = "other.example:1080"
	u.User = url.UserPassword("n@me", proxyLoginMask)
	post(`{"theme":"dark","lang":"en","proxy":"` + u.String() + `"}`)
	if s := settings.Load(); strings.Contains(s.Proxy, "p%40ss") || strings.Contains(s.Proxy, proxyLoginMask) {
		t.Fatalf("a new host was given the saved password: saved %q", s.Proxy)
	}
	next := "http://third.example:7890"
	post(`{"theme":"dark","lang":"en","proxy":"` + next + `"}`)
	if s := settings.Load(); s.Proxy != next || s.ProxyCustom != next {
		t.Fatalf("a new custom proxy: saved %q, remembered %q", s.Proxy, s.ProxyCustom)
	}
}
