package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The Usage page's ranking tab reads /api/usage/rank, the same ranking
// the gateway's /v1/magpie/usage/rank answers, in the reader's own zone: a
// provider set up and not hidden is offered for removal, a deleted one is
// kept in the ranking under its old name and never offered again, and a
// provider with too few calls to say anything is named beside it.
func TestUsageRankRoute(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "quiet", Name: "Quiet", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m2"}, Hidden: true}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "gone", Name: "Gone", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m3"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Delete("gone"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < usageapi.RankMinCalls; i++ {
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "plan", Model: "m1", Input: 100, Output: 50, Status: 200, TTFT: 300, Millis: 5000})
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "quiet", Model: "m2", Input: 100, Output: 50, Status: 200, TTFT: 300, Millis: 5000})
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "gone", Model: "m3", Input: 100, Output: 50, Status: 200, TTFT: 300, Millis: 5000})
	}
	usage.Append(usage.Record{Time: now, Agent: "codex", Provider: "plan", Model: "m1", Input: 100, Output: 50, Status: 200})
	get := func(path string) usageapi.Ranking {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var r usageapi.Ranking
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := get("/api/usage/rank?period=all")
	if len(r.Providers) != 3 || r.Providers[0].ID != "plan" || r.Providers[0].Rank != 1 {
		t.Fatalf("ranked: %+v", r.Providers)
	}
	byID := map[string]usageapi.RankEntry{}
	for _, e := range r.Providers {
		byID[e.ID] = e
	}
	if !byID["plan"].Removable || byID["quiet"].Removable {
		t.Fatal("removable: plan is offered, quiet is not:", byID["plan"], byID["quiet"])
	}
	if byID["gone"].Removable || byID["gone"].Removed == nil || byID["gone"].Name != "Gone" {
		t.Fatalf("a deleted provider: %+v", byID["gone"])
	}
	// a model's own place under its provider, and the words the page says
	e := byID["plan"]
	if len(e.Models) != 1 || e.Models[0].Model != "m1" || e.Models[0].Score != e.Score {
		t.Fatalf("plan's models: %+v", e.Models)
	}
	for _, p := range e.Parts {
		if !isRankWord(p.Key) {
			t.Fatalf("the page has no word for %q", p.Key)
		}
	}
	// read in the reader's zone: the period's end is that zone's now
	if e.Days != 1 {
		t.Fatalf("days: %+v", e)
	}
	// a period named wrongly is read as the period a reader gets without one
	if r2 := get("/api/usage/rank?period=nonsense"); r2.Period != usage.Month {
		t.Fatalf("an unnamed period: %+v", r2.Period)
	}
}

// isRankWord is whether key is one of the ranking's own words, which the
// page translates: none of them is a vendor's type or a word of its body.
func isRankWord(key string) bool {
	switch key {
	case "served", "stood", "fast", "soon", "fresh",
		"steady", "failing", "slow", "slow-start", "unpriced", "identity",
		"rate_limit", "quota", "credit", "auth", "overflow", "loop",
		"restricted", "verify", "refused", "prompt", "cut", "notice", "upstream", "failed":
		return true
	}
	return false
}

// The ranking names the log version it was read at, and a HEAD asks that
// version alone: the Usage page's quiet read asks it before reading the
// standings again, so one unchanged log isn't ranked every 5 s (P1-8).
func TestUsageRankRouteNamesTheLogVersion(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < usageapi.RankMinCalls; i++ {
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "plan", Model: "m1", Input: 100, Output: 50, Status: 200})
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/usage/rank?period=all", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET: %d %s", w.Code, w.Body)
	}
	version := w.Header().Get("X-Magpie-Log-Version")
	if version == "" {
		t.Fatal("the ranking names no log version")
	}
	var r usageapi.Ranking
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if got := strconv.FormatUint(r.LogVersion, 10); got != version {
		t.Fatalf("the JSON says log version %s, the header %s", got, version)
	}
	// the version alone, without the standings
	h := httptest.NewRecorder()
	mux.ServeHTTP(h, httptest.NewRequest("HEAD", "/api/usage/rank", nil))
	if h.Code != http.StatusNoContent {
		t.Fatalf("HEAD: %d %s", h.Code, h.Body)
	}
	if got := h.Header().Get("X-Magpie-Log-Version"); got != version {
		t.Fatalf("the HEAD names log version %q, the standings %q", got, version)
	}
	if h.Body.Len() != 0 {
		t.Fatalf("a HEAD carried %d bytes of ranking", h.Body.Len())
	}
}

// The Usage page asks the ranking's version with a HEAD every 5 s. The
// API's held middleware takes what it doesn't know for a write and calls
// provider.Changed after it, which forgets every file read and drops what
// was held; a read taken for a write made a write event every 5 s. Through
// the API's own wrapping, the quiet HEAD is a read: the stamp it leaves is
// the one it found.
func TestUsageRankHeadIsNoWrite(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	h := held(mux)
	before := provider.StampNow()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("HEAD", "/api/usage/rank", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("HEAD: %d %s", w.Code, w.Body)
	}
	if after := provider.StampNow(); after != before {
		t.Fatalf("a read-only HEAD dropped what was held: %+v, then %+v", before, after)
	}
}
