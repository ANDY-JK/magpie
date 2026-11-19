package gateway

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// /api/process carries the vendors' swaps of the running window: the total
// Substituted reads of the 24h counters, one number a look at the process
// pays for, 0 nothing counted, a window that ran out read as none. The
// field is omitempty: nothing counted is left out of the reply.
func TestProcessNowCarriesTheVendorsSwaps(t *testing.T) {
	fresh(t)
	resetScores()       // the total is the counters' whole: this test's own
	defer resetScores() // the package's tests share the counters' provider ids
	p := provider.Provider{ID: "swap-count", Name: "Swap", Key: "sk-x", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "n"}}
	m := candidate{p: p, model: "m", rest: "swap-count"}
	n := candidate{p: p, model: "n", rest: "swap-count"}
	for i := 0; i < 3; i++ {
		scoreSubstituted(m.restID())
	}
	for i := 0; i < 2; i++ {
		scoreSubstituted(n.restID())
	}
	// one window ran out while magpie was off: its swaps stand nothing for
	scoreCounters.Lock()
	scoreCounters.m["swap-stale/m"] = scoreCounter{substituted: 4, lastReset: time.Now().Add(-25 * time.Hour)}
	scoreCounters.Unlock()
	if got := ProcessNow().Substitutions24h; got != 5 {
		t.Fatalf("the reading says %d vendors' swaps, want 5 (a stale window reads none)", got)
	}
	// nothing counted is 0, the field's omitempty leaves it out of the
	// reply the page reads
	resetScores()
	if got := ProcessNow().Substitutions24h; got != 0 {
		t.Fatalf("nothing counted read %d, want 0", got)
	}
}

// /api/process carries the vendors' refusals of the running window beside
// the swaps: the total refusalsTotal reads of the 24h counters (what
// scoreRefused counted on the request's path), one number a look at the
// process pays for, 0 nothing counted, a window that ran out read as none.
func TestProcessNowCarriesTheVendorsRefusals(t *testing.T) {
	fresh(t)
	resetScores()       // the total is the counters' whole: this test's own
	defer resetScores() // the package's tests share the counters' provider ids
	p := provider.Provider{ID: "refusal-count", Name: "Refusals", Key: "sk-x", Chat: "http://127.0.0.1:1/v1", Models: []string{"m", "n"}}
	m := candidate{p: p, model: "m", rest: "refusal-count"}
	n := candidate{p: p, model: "n", rest: "refusal-count"}
	for i := 0; i < 4; i++ {
		scoreRefused(m.restID())
	}
	scoreRefused(n.restID())
	// one window ran out while magpie was off: its refusals stand nothing for
	scoreCounters.Lock()
	scoreCounters.m["refusal-stale/m"] = scoreCounter{refusals: 3, lastReset: time.Now().Add(-25 * time.Hour)}
	scoreCounters.Unlock()
	if got := ProcessNow().Refusals24h; got != 5 {
		t.Fatalf("the reading says %d vendors' refusals, want 5 (a stale window reads none)", got)
	}
	// nothing counted is 0, the field's omitempty leaves it out of the
	// reply the page reads
	resetScores()
	if got := ProcessNow().Refusals24h; got != 0 {
		t.Fatalf("nothing counted read %d, want 0", got)
	}
}
