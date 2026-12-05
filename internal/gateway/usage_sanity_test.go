package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// sanityUpstream answers every Chat call with the usage it is given.
func sanityUpstream(t *testing.T, prompt, completion int) *atomic.Int64 {
	t.Helper()
	var calls atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":`+
			strconv.Itoa(prompt)+`,"completion_tokens":`+strconv.Itoa(completion)+`}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "k", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	return &calls
}

// A vendor's astronomical count is marked on the record and cut for the
// key's window: one reply can't fill the key, and the ledger keeps the
// number the vendor said beside the local estimate.
func TestUsageSanityStopsAstronomicalTokens(t *testing.T) {
	for _, tc := range []struct {
		name             string
		prompt, complete int
	}{
		{"prompt", 1000000, 5},
		{"output", 30, 1000000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			budget.Forget()
			now := pinLimitClock(t)
			calls := sanityUpstream(t, tc.prompt, tc.complete)
			keys, secrets := newCaller(t, "Capped")
			setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 2000})
			h := New().Handler()
			call := func() *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chatReq))
				r.Header.Set("Authorization", "Bearer "+secrets[0])
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}
			if w := call(); w.Code != 200 {
				t.Fatalf("first: %d %s", w.Code, w.Body.String())
			}
			st := budget.Of(access.Key{ID: keys[0].ID, Limit: &access.Limit{Period: "day", Tokens: 2000}}, now)
			if st == nil || st.Spent || st.Tokens >= 2000 {
				t.Fatalf("a suspect call filled the key: %+v", st)
			}
			rec := lastUsage(t)
			if !rec.SuspectUsage || rec.PromptEstimate <= 0 || rec.OutputEstimate <= 0 {
				t.Fatalf("record not marked suspect: %+v", rec)
			}
			if rec.Input != tc.prompt || rec.Output != tc.complete {
				t.Fatalf("the record doesn't keep what the vendor said: %+v", rec)
			}
			if w := call(); w.Code != 200 {
				t.Fatalf("the key was spent: %d %s", w.Code, w.Body.String())
			}
			if calls.Load() != 2 {
				t.Fatalf("the upstream was called %d times", calls.Load())
			}
		})
	}
}

// Ordinary counts and a vendor that counts less than the request aren't
// suspect, and count as they always did.
func TestUsageSanityKeepsNormalAndUnderreported(t *testing.T) {
	for _, tc := range []struct {
		name             string
		prompt, complete int
	}{
		{"normal", 300, 50},
		{"underreported", 10, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			budget.Forget()
			now := pinLimitClock(t)
			calls := sanityUpstream(t, tc.prompt, tc.complete)
			keys, secrets := newCaller(t, "Capped")
			setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 2000})
			h := New().Handler()
			call := func() *httptest.ResponseRecorder {
				r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chatReq))
				r.Header.Set("Authorization", "Bearer "+secrets[0])
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}
			if w := call(); w.Code != 200 {
				t.Fatalf("first: %d %s", w.Code, w.Body.String())
			}
			rec := lastUsage(t)
			if rec.SuspectUsage {
				t.Fatalf("an ordinary count was taken for a lie: %+v", rec)
			}
			st := budget.Of(access.Key{ID: keys[0].ID, Limit: &access.Limit{Period: "day", Tokens: 2000}}, now)
			if st == nil || st.Spent || st.Tokens != int64(tc.prompt+tc.complete) {
				t.Fatalf("the count changed: %+v, want %d", st, tc.prompt+tc.complete)
			}
			if w := call(); w.Code != 200 {
				t.Fatalf("the key was spent: %d %s", w.Code, w.Body.String())
			}
			if calls.Load() != 2 {
				t.Fatalf("the upstream was called %d times", calls.Load())
			}
		})
	}
}

// A try that failed and handed the request on billed too, and a relay's
// count there can fill the key as the served one's would: the failed
// try's row is judged the same as the last record's (failedRow,
// gateway.go), and the key still answers the next request.
func TestFailedTrysUsageIsJudgedToo(t *testing.T) {
	fresh(t)
	budget.Forget()
	now := pinLimitClock(t)
	// a: a 200 stream that counted a million input tokens before saying
	// anything, then failed, so the group asks b
	const failed = "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000000,\"completion_tokens\":5}}\n\n" +
		"data: {\"error\":{\"message\":\"upstream failed\",\"type\":\"server_error\"}}\n\n"
	a := &scripted{replies: []reply{{200, "text/event-stream", failed}}}
	b := &scripted{replies: []reply{{200, "application/json", `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":4}}`}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "g", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Capped")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 2000})
	h := New().Handler()
	call := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`))
		r.Header.Set("Authorization", "Bearer "+secrets[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call(); w.Code != 200 {
		t.Fatalf("first: %d %s", w.Code, w.Body.String())
	}
	var handed *usage.Record
	for _, rec := range usage.Load(time.Time{}) {
		if rec.HandedOn && rec.Provider == "a" {
			rec := rec
			handed = &rec
		}
	}
	if handed == nil {
		t.Fatalf("no handed-on row for the failed try: %+v", usage.Load(time.Time{}))
	}
	if !handed.SuspectUsage || handed.PromptEstimate <= 0 || handed.OutputEstimate <= 0 {
		t.Fatalf("the failed try's count wasn't judged: %+v", *handed)
	}
	if handed.Input != 1000000 || handed.Output != 5 {
		t.Fatalf("the failed try's row doesn't keep the vendor's numbers: %+v", *handed)
	}
	if st := budget.Of(access.Key{ID: keys[0].ID, Limit: &access.Limit{Period: "day", Tokens: 2000}}, now); st == nil || st.Spent || st.Tokens >= 2000 {
		t.Fatalf("a failed try filled the key: %+v", st)
	}
	if w := call(); w.Code != 200 {
		t.Fatalf("the key was spent by the failed try: %d %s", w.Code, w.Body.String())
	}
}
