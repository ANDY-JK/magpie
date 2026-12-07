package gui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// The routes that ask a vendor without a Save — Fetch models (list), a
// provider's model list (models), a balance and the decision API's detect —
// show a refusal without the key the vendor echoed, a key typed in the
// form and not saved included.
func TestProviderProbeErrorsKeepTheKeyOut(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	key := "relay-key-9f8e7d6c5b4a" // no rule's shape: only p's own key masks it
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusUnauthorized)
		_, _ = rw.Write([]byte(`{"error":{"message":"Incorrect API key provided: ` + key + `"}}`))
	}))
	defer srv.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return w
	}
	// the add form's Fetch models
	w := post("/api/provider/list", `{"name":"Relay","chat":"`+srv.URL+`/v1","key":"`+key+`"}`)
	if w.Code < 400 || strings.Contains(w.Body.String(), key) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	// a saved provider's model list
	if w := post("/api/provider/save", `{"id":"relay","name":"Relay","key":"`+key+`","chat":"`+srv.URL+`/v1","models":["m"],"new":true}`); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	w = post("/api/provider/models", `{"id":"relay","typed":true,"chat":"`+srv.URL+`/v1","models":["m"]}`)
	if w.Code < 400 || strings.Contains(w.Body.String(), key) {
		t.Fatalf("models: %d %s", w.Code, w.Body)
	}
	// the balance check
	w = post("/api/provider/balance", `{"id":"relay","balanceURL":"`+srv.URL+`/balance"}`)
	if !strings.Contains(w.Body.String(), "error") || strings.Contains(w.Body.String(), key) {
		t.Fatalf("balance: %d %s", w.Code, w.Body)
	}
	// Detect APIs' decision probe
	w = post("/api/provider/detect", `{"decide":"`+srv.URL+`/systemone","key":"`+key+`"}`)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), key) {
		t.Fatalf("detect: %d %s", w.Code, w.Body)
	}
}
