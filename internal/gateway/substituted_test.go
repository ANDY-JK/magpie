package gateway

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// fidelityCand is a candidate of provider/rest and model whose seat the
// vendor keeps answering with another model.
func fidelityCand(t *testing.T, rest, model string) candidate {
	t.Helper()
	p := provider.Provider{ID: rest, Name: "Fidelity", Key: "sk-x", Chat: "http://127.0.0.1:1/v1", Models: []string{model}}
	return candidate{p: p, model: model, rest: rest}
}

// A vendor that answered with another model is not a failure: the answer
// came. Counting it (scoreSubstituted) never rests the seat, never touches
// its health record and never makes it a failed attempt, so the stability
// word and the routing's health layer keep seeing it as an answered model.
func TestSubstitutedCountsNeverFail(t *testing.T) {
	fresh(t)
	resetScores() // the counters' total is the package's: this test's own
	defer resetScores()
	c := fidelityCand(t, "fidelity", "m")
	for i := 0; i < 3; i++ {
		scoreSubstituted(c.restID())
	}
	restingUntil.Lock()
	rests := map[string]bool{}
	for k := range restingUntil.m {
		rests[k] = true
	}
	restingUntil.Unlock()
	if rests["fidelity/m"] || rests["fidelity"] {
		t.Fatalf("counting a swap rested the seat: %v", rests)
	}
	modelHealth.Lock()
	h := modelHealth.m[c.restID()]
	modelHealth.Unlock()
	if h.wins+h.loss != 0 {
		t.Fatalf("counting a swap noted a health observation: %+v", h)
	}
	scoreCounters.Lock()
	s := scoreCounters.m[c.restID()]
	scoreCounters.Unlock()
	if s.substituted != 3 || s.fails != 0 || s.attempts != 0 {
		t.Fatalf("the counter says %+v, want 3 substituted and nothing failed", s)
	}
}

// With the fidelity's off, a swap is kept nowhere: the row's own Served
// field alone (settings' ModelFidelityKept).
func TestSubstitutedOffRecordsNothing(t *testing.T) {
	fresh(t)
	st := settings.Load()
	st.ModelFidelity = "off"
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	defer func() { // the file that never chose, the next test's
		st.ModelFidelity = ""
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
	}()
	c := fidelityCand(t, "fidelity-off", "m")
	scoreSubstituted(c.restID())
	scoreCounters.Lock()
	_, kept := scoreCounters.m[c.restID()]
	scoreCounters.Unlock()
	if kept {
		t.Fatal("a swap was kept with the fidelity's off")
	}
	if subs := substitutedSeats([]candidate{c}); len(subs) != 0 {
		t.Fatalf("the seats read %v with the fidelity's off, want nothing", subs)
	}
}

// A counter whose window ran out is started over in place: the swaps it
// counted stand nothing for, and a seat's rows read them as none.
func TestSubstitutedWindowRanOutReadsNothing(t *testing.T) {
	fresh(t)
	c := fidelityCand(t, "fidelity-aged", "m")
	scoreCounters.Lock()
	scoreCounters.m[c.restID()] = scoreCounter{substituted: 5, lastReset: time.Now().Add(-25 * time.Hour)}
	scoreCounters.Unlock()
	if subs := substitutedSeats([]candidate{c}); len(subs) != 0 {
		t.Fatalf("a window over a day read %v, want nothing", subs)
	}
	// the next count starts the window again, from nothing
	scoreSubstituted(c.restID())
	scoreCounters.Lock()
	s := scoreCounters.m[c.restID()]
	scoreCounters.Unlock()
	if s.substituted != 1 {
		t.Fatalf("after the window ran out the counter says %+v, want one", s)
	}
}

// substitutedSeats is how the routing's rows read it: one lock for every
// candidate, the freshest window alone, and a candidate that counted
// nothing reads none.
func TestSubstitutedSeatsReadTheCounters(t *testing.T) {
	fresh(t)
	p := provider.Provider{ID: "fidelity-batch", Name: "Fidelity", Key: "sk-x", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "n"}}
	m := candidate{p: p, model: "m", rest: "fidelity-batch"}
	n := candidate{p: p, model: "n", rest: "fidelity-batch"}
	for i := 0; i < 3; i++ {
		scoreSubstituted(m.restID())
	}
	for i := 0; i < 7; i++ {
		scoreSubstituted(n.restID())
	}
	subs := substitutedSeats([]candidate{m, n, n})
	if subs[m.restID()] != 3 || subs[n.restID()] != 7 {
		t.Fatalf("the batch read %v, want 3 for m and 7 for n", subs)
	}
	// a candidate that counted nothing is not in the map
	zero := fidelityCand(t, "fidelity-none", "m")
	if got := substitutedSeats([]candidate{zero}); len(got) != 0 {
		t.Fatalf("nothing counted reads %v, want an empty map", got)
	}
}
