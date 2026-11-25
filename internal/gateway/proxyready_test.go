package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
)

// The account-risk audit (B-04): a provider whose proxy is down is not
// called at all — no fallback to direct, which would send its account's
// request from another address — and says proxyDown on its trace row.
// A provider on this computer's own network goes direct, so it is unaffected.
// The proxy is the provider's own, never settings': a test that saved one
// there would write the user's settings file.
func TestProxyDownIsNotCalled(t *testing.T) {
	fresh(t)
	netproxy.ResetProxyProbe()
	called := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "downstream", Name: "Downstream", Key: "k", Chat: up.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	// the plan's candidate is left out, with proxyDown on its trace row
	s := New()
	cs, pl := s.plan(provider.Provider{ID: "downstream", Name: "Downstream", Key: "k", Chat: up.URL + "/v1", Proxy: "socks5://127.0.0.1:1", Models: []string{"m"}}, "m", provider.Chat, need{})
	cs, pl = proxyReadyFilter(cs, pl, provider.Chat)
	if len(cs) != 0 || len(pl.left) == 0 || !pl.left[0].ProxyDown {
		t.Fatalf("a dead proxy's plan: %d candidates, left %+v", len(cs), pl.left)
	}
	if called != 0 {
		t.Fatalf("the vendor was called %d times through a dead proxy", called)
	}
}

// No global proxy (or a direct one): a provider is called as usual — the
// guard must not skip every request.
func TestProxyGuardLeavesDirectAlone(t *testing.T) {
	fresh(t)
	netproxy.ResetProxyProbe()
	called := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "direct-prov", Name: "Direct", Key: "k", Chat: up.URL + "/v1", Proxy: "direct", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	body := []byte(`{"model":"direct-prov/m","messages":[{"role":"user","content":"hi"}],"stream":false}`)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(body))))
	if rec.Code != 200 || called != 1 {
		t.Fatalf("a direct-provider: %d, called %d times: %s", rec.Code, called, rec.Body)
	}
}
