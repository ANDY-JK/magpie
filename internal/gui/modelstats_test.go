package gui

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// /api/model-stats asks for a period and answers for every model that had a
// call in it, whatever the ranking's RankMinCalls: a model called twice is
// still there with its one failure, and the ranking's score rides along only
// where the period held enough calls. Calls, errors, first token and speed
// are the period's own.
func TestModelPeriodStats(t *testing.T) {
	sandboxHome(t)
	now := time.Now()
	recs := []usage.Record{
		// quick: two streamed replies, 200 tokens in 2s after a mean 500ms
		{Time: now.Add(-time.Hour), Provider: "quick", Model: "glm", Output: 200, Millis: 2400, TTFT: 400, Status: 200},
		{Time: now.Add(-time.Hour), Provider: "quick", Model: "glm", Output: 200, Millis: 2600, TTFT: 600, Status: 200},
		// rare: two calls, one failed; under RankMinCalls, still listed
		{Time: now.Add(-time.Hour), Provider: "rare", Model: "kimi", Output: 100, Millis: 1200, TTFT: 300, Status: 200},
		{Time: now.Add(-time.Hour), Provider: "rare", Model: "kimi", Status: 500},
		// old: in the month, not in the week
		{Time: now.AddDate(0, 0, -10), Provider: "old", Model: "legacy", Output: 10, Millis: 500, TTFT: 100, Status: 200},
	}
	for i := 0; i < 6; i++ { // solid: enough calls to rank, one failed
		r := usage.Record{Time: now.Add(-time.Duration(i+1) * time.Minute), Provider: "solid", Model: "glm", Output: 100, Millis: 1200, TTFT: 300, Status: 200}
		if i == 5 {
			r.Output, r.Millis, r.TTFT, r.Status = 0, 0, 0, 500
		}
		recs = append(recs, r)
	}
	for _, r := range recs {
		usage.Append(r)
	}
	mux := http.NewServeMux()
	modelStatsAPI(mux)
	get := func(period string) map[string]modelStatJSON {
		t.Helper()
		path := "/api/model-stats"
		if period != "" {
			path += "?period=" + period
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var got map[string]modelStatJSON
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	week := get("7d")
	if s, ok := week["quick/glm"]; !ok || s.Calls != 2 || s.Errors != 0 || s.Timed != 2 || s.TTFT != 500 || math.Abs(s.TPS-100) > 1 {
		t.Errorf("quick/glm in 7d = %+v (present %v); want 2 calls, 500ms, 100 tok/s", s, ok)
	}
	if s, ok := week["rare/kimi"]; !ok || s.Calls != 2 || s.Errors != 1 || s.Timed != 1 || s.TTFT != 300 || math.Abs(s.TPS-100.0/0.9) > 1 {
		t.Errorf("rare/kimi in 7d = %+v (present %v); want the twice-called model with its 1 error", s, ok)
	} else if s.Score != nil || s.Grade != "" {
		t.Errorf("rare/kimi = %+v; want no rank score under RankMinCalls", s)
	}
	if s, ok := week["solid/glm"]; !ok || s.Calls != 6 || s.Errors != 1 || s.Timed != 5 || s.TTFT != 300 {
		t.Errorf("solid/glm in 7d = %+v (present %v); want 6 calls, 1 error, 5 timed", s, ok)
	} else {
		if s.Score == nil || s.Grade == "" || len(s.Parts) == 0 {
			t.Errorf("solid/glm = %+v; want the ranking's score, grade and parts", s)
		}
		if len(s.Causes) != 1 || s.Causes[0].Key != "upstream" || s.Causes[0].Count != 1 {
			t.Errorf("solid/glm causes = %+v; want 1 upstream", s.Causes)
		}
	}
	if _, ok := week["old/legacy"]; ok {
		t.Errorf("old/legacy is before the week; want nothing")
	}
	if _, ok := get("30d")["old/legacy"]; !ok {
		t.Errorf("old/legacy is in the month; want it")
	}
	if _, ok := get("")["old/legacy"]; !ok {
		t.Errorf("no period is the month; want old/legacy")
	}
}
