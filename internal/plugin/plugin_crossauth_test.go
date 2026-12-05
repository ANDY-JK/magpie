package plugin

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// try is the attempts a plugin made at a sign-in, as its model name and its
// fetch reply carry them.
type try struct {
	OtherSet    string `json:"otherSet"`
	OtherRemove string `json:"otherRemove"`
	OwnSet      string `json:"ownSet"`
}

func readTry(t *testing.T, s string) try {
	t.Helper()
	var v try
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("the plugin's report %q is not a report: %v", s, err)
	}
	return v
}

// A plugin's client was the host's, and client.auth.set/remove wrote
// whatever provider id the plugin named: a plugin with a hardcoded or
// mistyped id silently overwrote or deleted another subscription's first
// account (the report's plugin-3). The client now belongs to its plugin: a
// request may change only its own account, and a hook outside a request only
// a provider the plugin serves. The plugin's own sign-in still saves.
func TestCrossProviderAuth(t *testing.T) {
	sandbox(t)
	t.Setenv("CROSS_ID", "crossa")
	t.Setenv("CROSS_OTHER", "other")
	// another service's sign-in, already saved
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), []byte(`{"other":{"type":"api","key":"other-key"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/crossauth/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}

	// outside a request: the config hook may save its own provider's
	// sign-in, not another one's
	ps, err := Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var cross *Provider
	for i := range ps {
		if ps[i].ID == "crossa" {
			cross = &ps[i]
		}
	}
	if cross == nil || len(cross.Models) == 0 {
		t.Fatalf("Providers = %+v; want crossa with its model", ps)
	}
	outside := readTry(t, cross.Models[0].Name)
	if !strings.Contains(outside.OtherSet, "is not a provider") || !strings.Contains(outside.OtherSet, "(crossa)") {
		t.Errorf("an unscoped set of another provider was not refused: %q", outside.OtherSet)
	}
	if !strings.Contains(outside.OtherRemove, "auth.remove") || !strings.Contains(outside.OtherRemove, "is not a provider") {
		t.Errorf("an unscoped remove of another provider was not refused: %q", outside.OtherRemove)
	}
	if outside.OwnSet != "ok" {
		t.Errorf("the plugin's own sign-in was not saved outside a request: %q", outside.OwnSet)
	}
	all := authFile(t)
	if got := all["other"]; got["key"] != "other-key" || got["type"] != "api" {
		t.Fatalf("the other provider's sign-in changed: %v", got)
	}
	if got := all["crossa"]; got["key"] != "own-config" {
		t.Fatalf("the plugin's own sign-in is %v, want its config hook's own-config", got)
	}

	// inside a request: only the account that request runs in
	res, err := Fetch(ctx, FetchRequest{
		Provider: "crossa", Model: "cross-1", NPM: "@ai-sdk/openai-compatible",
		URL: "https://cross.invalid/v1/chat/completions", Method: "POST",
		Headers: map[string]string{"content-type": "application/json"},
		Body:    []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	scoped := readTry(t, string(body))
	if !strings.Contains(scoped.OtherSet, "not the provider this request is for (crossa)") {
		t.Errorf("a request set another provider's sign-in: %q", scoped.OtherSet)
	}
	if !strings.Contains(scoped.OtherRemove, "not the provider this request is for (crossa)") {
		t.Errorf("a request removed another provider's sign-in: %q", scoped.OtherRemove)
	}
	if scoped.OwnSet != "ok" {
		t.Errorf("a request did not save its own account: %q", scoped.OwnSet)
	}
	all = authFile(t)
	if got := all["other"]; got["key"] != "other-key" || got["type"] != "api" {
		t.Fatalf("a request changed the other provider's sign-in: %v", got)
	}
	if got := all["crossa"]; got["key"] != "own-fetch" {
		t.Fatalf("a request's own sign-in is %v, want own-fetch", got)
	}
}
