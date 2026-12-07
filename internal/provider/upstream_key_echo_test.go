package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/redact"
)

// A vendor that refuses a test and echoes the key it refused must not put
// that key in the result the page, the CLI and the request log show: the
// key the provider holds is masked, and another channel's key the vendor
// echoes in the same words is scrubbed.
func TestTestErrorKeepsTheKeyOut(t *testing.T) {
	probeHome(t)
	rows := probeRows(t)
	key := "sk-live-1234567890abcdef"
	other := "sk-live-OTHER-0987654321"
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = rw.Write([]byte(`{"data":[{"id":"gpt-6-sol"}]}`))
			return
		}
		rw.WriteHeader(http.StatusUnauthorized)
		_, _ = rw.Write([]byte(`{"error":{"message":"Incorrect API key provided: ` + key + `; another channel's ` + other + `"}}`))
	}))
	defer srv.Close()
	p := Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: key, KeyProtocol: Chat, Models: []string{"gpt-6-sol"}}
	got := p.Test(context.Background())
	if len(got) != 1 || got[0].Status != http.StatusUnauthorized {
		t.Fatalf("results %+v", got)
	}
	for _, k := range []string{key, other} {
		if strings.Contains(got[0].Error, k) {
			t.Errorf("the result says the key %q: %q", k, got[0].Error)
		}
	}
	if !strings.Contains(got[0].Error, "Incorrect API key") {
		t.Errorf("the vendor's words are gone: %q", got[0].Error)
	}
	for _, r := range rows() {
		for _, k := range []string{key, other} {
			if strings.Contains(r.Error, k) {
				t.Errorf("the row for %s %s says the key %q: %q", r.Kind, r.Endpoint, k, r.Error)
			}
		}
	}
}

// A test makes its provider's key known to Scrub, so text kept or shown
// elsewhere — a model's self-report, the request log, the ledger — loses a
// key no rule has a shape for. Without that, a relay's own key echoed in
// such text went as written.
func TestTestMakesItsKeyKnownToScrub(t *testing.T) {
	probeHome(t)
	key := "relay-key-9f8e7d6c5b4a" // no rule's shape: only known can find it
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = rw.Write([]byte(`{"data":[{"id":"gpt-6-sol"}]}`))
			return
		}
		rw.WriteHeader(http.StatusUnauthorized)
		_, _ = rw.Write([]byte(`{"error":{"message":"Incorrect API key provided: ` + key + `"}}`))
	}))
	defer srv.Close()
	p := Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: key, KeyProtocol: Chat, Models: []string{"gpt-6-sol"}}
	p.Test(context.Background())
	said := "the vendor said " + key + " was refused"
	if got := redact.Scrub(said); strings.Contains(got, key) {
		t.Fatalf("the tested provider's key is not known to Scrub: %q", got)
	}
}

// A model's self-report reaches a result without the key the vendor echoed
// in it: the identity a capability probe keeps goes through Scrub too.
func TestTestIdentityKeepsTheKeyOut(t *testing.T) {
	probeHome(t)
	key := "relay-key-9f8e7d6c5b4a"
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		said := "hi"
		if len(in.Messages) > 0 && strings.Contains(in.Messages[0].Content, "name of the model") {
			said = "I am " + key
		}
		_, _ = rw.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"` + said + `"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	p := Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: key, KeyProtocol: Chat, Models: []string{"m"}}
	rs := p.TestIdentity(context.Background(), []string{"m"})
	if len(rs) != 1 || rs[0].Identity == "" {
		t.Fatalf("results %+v", rs)
	}
	if strings.Contains(rs[0].Identity, key) {
		t.Fatalf("the identity kept the key: %q", rs[0].Identity)
	}
}
