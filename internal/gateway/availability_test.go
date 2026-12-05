package gateway

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The Doctor's availability fold: a turn a failed member handed to another
// is one that kept going, a turn nobody answered is one that ended, and a
// turn the caller canceled is nobody's failure. It rides on the same day's
// history as the tallies — no second read of the file. Only a turn counts:
// a call the agent makes on the side (a title, a prediction) is not one.
func TestAvailabilityFold(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // its own day, not a -count=2 run's first
	now := historyNoon(t)
	saveRoute(Route{ID: 1, Time: now, Turn: true, Done: true, Tries: []Try{
		{Done: true, Status: 502, Fail: failCut},
		{Done: true, Status: 200},
	}})
	saveRoute(Route{ID: 2, Time: now.Add(time.Second), Turn: true, Done: true, Tries: []Try{
		{Done: true, Status: 502, Fail: failNotice},
	}})
	saveRoute(Route{ID: 3, Time: now.Add(2 * time.Second), Turn: true, Done: true, Tries: []Try{
		{Done: true, Status: 200},
	}})
	saveRoute(Route{ID: 4, Time: now.Add(3 * time.Second), Turn: true, Done: true, Tries: []Try{
		{Done: true, Fail: failCanceled},
	}})
	// The agent went away after a member failed: the turn is the agent's
	// to end, not a loss, and the cancel is no cause of one.
	saveRoute(Route{ID: 5, Time: now.Add(4 * time.Second), Turn: true, Done: true, Tries: []Try{
		{Done: true, Status: 502, Fail: failNotice},
		{Done: true, Fail: failCanceled},
	}})
	// The same when another member failed before the cancel: the last try
	// isn't the one that says what became of the turn.
	saveRoute(Route{ID: 6, Time: now.Add(5 * time.Second), Turn: true, Done: true, Tries: []Try{
		{Done: true, Status: 502, Fail: failNotice},
		{Done: true, Fail: failCanceled},
		{Done: true, Status: 502, Fail: failNotice},
	}})
	// A side call that failed is no turn, however it ended.
	saveRoute(Route{ID: 7, Time: now.Add(6 * time.Second), Kind: "thread_title", Done: true, Tries: []Try{
		{Done: true, Status: 502, Fail: failNotice},
	}})
	// So is a side call that names no kind (a side route, a decision
	// model): the marker says it, not the kind.
	saveRoute(Route{ID: 8, Time: now.Add(7 * time.Second), Done: true, Tries: []Try{
		{Done: true, Status: 502, Fail: failNotice},
	}})

	a := AvailabilityOf()
	if a.Turns != 6 || a.Recovered != 1 || a.Lost != 1 {
		t.Fatalf("availability = %+v, want 6 turns, 1 recovered, 1 lost", a)
	}
	if a.Causes[failNotice] != 1 || len(a.Causes) != 1 {
		t.Errorf("causes = %v, want only one notice", a.Causes)
	}

	// a second read folds nothing twice
	if a2 := AvailabilityOf(); a2.Turns != a.Turns || a2.Recovered != a.Recovered || a2.Lost != a.Lost {
		t.Fatalf("a second read changed the fold: %+v then %+v", a, a2)
	}

	// The marker is written even when false: only an older line has none.
	day, err := os.ReadFile(filepath.Join(HistoryDir(), now.Format(dayForm)+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(day, []byte(`"turn":true`)) || !bytes.Contains(day, []byte(`"turn":false`)) {
		t.Errorf("a line lost its turn marker: %s", day)
	}
}

// A day written before routes carried the marker is read by what its lines
// say: a side call has its kind or its subagent, and was never a turn; the
// rest were turns. The day's numbers hold across the change.
func TestAvailabilityFoldReadsLinesWithoutTheMarker(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	now := historyNoon(t)
	at := now.Format(time.RFC3339Nano)
	lines := strings.Join([]string{
		`{"time":"` + at + `","done":true,"tries":[{"done":true,"status":502,"fail":"notice"}]}`,
		`{"time":"` + at + `","done":true,"kind":"thread_title","tries":[{"done":true,"status":502,"fail":"notice"}]}`,
		`{"time":"` + at + `","done":true,"sub":"agent-1","tries":[{"done":true,"status":502,"fail":"notice"}]}`,
	}, "\n") + "\n"
	if err := os.MkdirAll(HistoryDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(HistoryDir(), now.Format(dayForm)+".jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	a := AvailabilityOf()
	if a.Turns != 1 || a.Lost != 1 || a.Causes[failNotice] != 1 {
		t.Fatalf("legacy fold = %+v, want 1 turn, 1 lost, one notice", a)
	}
}

// A request whose images couldn't be described ends with a row of its own
// (notDescribed). It is the agent's turn, so the day's availability fold
// counts it: a row without the marker was dropped whole, and the turn that
// a failed describe cut short vanished from the day.
func TestUndescribedRequestCountsAsATurn(t *testing.T) {
	s, u := eyed(t) // a HOME of its own
	now := historyNoon(t)
	u.fail = true
	code, body := postAs(t, s, "", pastedImage)
	if code != http.StatusBadGateway || !strings.Contains(body, "couldn't describe the image") {
		t.Fatalf("the undescribed request = %d %s", code, body)
	}
	rs := routesOf(s, "probe/text")
	if len(rs) != 1 || !rs[0].Turn {
		t.Fatalf("the undescribed request's rows = %+v, want its own, a turn", rs)
	}
	r := rs[0]
	r.Time = now
	saveRoute(r)
	if a := AvailabilityOf(); a.Turns != 1 || a.Lost != 0 || a.Recovered != 0 {
		t.Fatalf("availability = %+v, want 1 turn and no loss", a)
	}
}

// A request held before routing and answered 504 has the row that showed
// it (giveUp). It is the agent's turn too: the day's fold counts it, where
// a row without the marker was dropped whole.
func TestHeldRequestCountsAsATurn(t *testing.T) {
	unroutedLimits(t, 50*time.Millisecond, time.Second)
	s, _ := slowEyed(t, 0) // a HOME of its own
	now := historyNoon(t)
	heldSight(t, s)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	code, body, err := postWhole(srv, strings.NewReader(pastedImage))
	if err != nil || code != http.StatusGatewayTimeout {
		t.Fatalf("the held request = %d %s %v", code, body, err)
	}
	// The 504 goes to the client before the route it ends is marked done.
	var rs []Route
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		rs = routesOf(s, "probe/text")
		if len(rs) == 1 && rs[0].Done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the held request's rows = %+v, want its own, done", rs)
		}
	}
	if !rs[0].Turn {
		t.Fatalf("the held request's row = %+v, want a turn", rs[0])
	}
	r := rs[0]
	r.Time = now
	saveRoute(r)
	if a := AvailabilityOf(); a.Turns != 1 || a.Lost != 0 || a.Recovered != 0 {
		t.Fatalf("availability = %+v, want 1 turn and no loss", a)
	}
}

// A request refused before any candidate was tried — here every account is
// at its usage cap — never began a route, and was missing from the day's
// turns and losses. It is now a lost turn, and the model's outage is said
// as one whose every candidate rests.
func TestPreRouteRefusalIsALostTurn(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	newResetBackend(t)
	capUsage(t, map[string]float64{"me@example.com": 75, "spare@example.com": 92})
	for user, cap := range map[string]int{"me@example.com": 70, "spare@example.com": 90} {
		if err := provider.SetAccountCap("codex", user, cap); err != nil {
			t.Fatal(err)
		}
	}
	var said []string
	AllDownAlert = func(model string) { said = append(said, model) }
	t.Cleanup(func() { AllDownAlert = nil })

	srv := New()
	code, body := resetPost(t, srv)
	if code != 429 {
		t.Fatalf("the refused turn = %d %s", code, body)
	}
	if len(said) != 1 || said[0] == "" {
		t.Fatalf("the model's outage said as %v, want it once", said)
	}
	saveRoute(refusedRoute(t, srv))
	a := AvailabilityOf()
	if a.Turns != 1 || a.Lost != 1 {
		t.Fatalf("availability = %+v, want 1 turn and 1 lost", a)
	}
	if a.Causes[failCanceled] != 0 {
		t.Errorf("the refusal was a cancel: %v", a.Causes)
	}
}

// An account pinned while it rests is refused before any candidate is
// tried, as every account at its cap is: the turn is lost, not missing.
func TestPinnedRestingIsALostTurn(t *testing.T) {
	heads := twoAccounts(t)
	restingUntil.Lock()
	restingUntil.m["codex@me@example.com"] = time.Now().Add(time.Hour)
	restingUntil.note["codex@me@example.com"] = Rest{Why: failQuota}
	restingUntil.Unlock()
	t.Cleanup(func() {
		restingUntil.Lock()
		delete(restingUntil.m, "codex@me@example.com")
		delete(restingUntil.note, "codex@me@example.com")
		restingUntil.Unlock()
	})

	srv := New()
	code, body := pinnedPost(t, srv, "/v1/responses", "codex/gpt-5.5", "me@example.com")
	if code != 429 {
		t.Fatalf("the pinned turn = %d %s", code, body)
	}
	if len(*heads) != 0 {
		t.Fatalf("asked upstream: %v", *heads)
	}
	saveRoute(refusedRoute(t, srv))
	if a := AvailabilityOf(); a.Turns != 1 || a.Lost != 1 {
		t.Fatalf("availability = %+v, want 1 turn and 1 lost", a)
	}
}

// refusedRoute is the route a request refused before any candidate was
// tried leaves now: done, marked a turn, and carrying the refusal as its
// only try. A history write is the day's alone, and the test writes it as
// the gateway would once the request is done.
func refusedRoute(t *testing.T, srv *Server) Route {
	t.Helper()
	var found []Route
	for _, r := range srv.Trace(context.Background(), 0, 0).Routes {
		if r.Turn && r.Done {
			found = append(found, r)
		}
	}
	if len(found) != 1 || found[0].Status < 400 || len(found[0].Tries) != 1 || !found[0].Tries[0].Done {
		t.Fatalf("refused routes = %+v, want one done, failed turn with one try", found)
	}
	return found[0]
}
