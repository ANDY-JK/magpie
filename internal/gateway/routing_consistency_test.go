package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A provider set to serve no models (Select none, nothing picked) is never
// routed to: its models are not in the catalog, so a request naming one is
// refused as unknown before any member is chosen, and its upstream is never
// asked. NoModels with models listed is not that provider: normalize() turns
// the flag off when Models is non-empty (provider.go:1715-1717), so the
// fixture here leaves Models empty.
func TestNoModelsProviderIsNotRoutedTo(t *testing.T) {
	fresh(t)
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"served"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{
		ID: "prov", Name: "Prov", Key: "k", NoModels: true,
		Chat: up.URL + "/v1", Anthropic: up.URL,
	}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("prov")
	if err != nil || !p.ServesNone() {
		t.Fatalf("fixture is not a no-models provider: %+v %v", p, err)
	}
	s := New()
	code, body := postAs(t, s, "s1", `{"model":"prov/m","messages":[{"role":"user","content":"hi"}]}`)
	// The no-models provider is not in the catalog, so Resolve fails and the
	// request is told the model is unknown (gateway.go:2268-2291); it never
	// reaches the "no member ready" path (gateway.go:2730-2734), which needs
	// a resolved model with no candidates.
	if code != http.StatusNotFound || !strings.Contains(body, "magpie knows no model") || !strings.Contains(body, "prov/m") {
		t.Fatalf("no-models provider asked: %d %s", code, body)
	}
	if strings.Contains(body, "no member ready") {
		t.Fatalf("no-models provider reached member choice: %s", body)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("no-models provider's upstream asked %d times", got)
	}
}
