package gateway

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The rungs a relay's model climbs while it keeps its letters: a day, three
// days, a week, a fortnight, and no longer than that.
func TestCapProbeLadderGrows(t *testing.T) {
	for streak, want := range map[int]time.Duration{
		1: 24 * time.Hour,
		2: 3 * 24 * time.Hour,
		3: 7 * 24 * time.Hour,
		4: 15 * 24 * time.Hour,
		9: 15 * 24 * time.Hour,
		0: 24 * time.Hour, // no success yet: the bottom
	} {
		if got := capProbeRung(streak); got != want {
			t.Errorf("streak %d: %s, want %s", streak, got, want)
		}
	}
}

// A record from before the ladder had an interval reads as the old seven
// days: zero would say "ask it now", and every settled model would be asked
// at once on the first start after the upgrade.
func TestCapProbeOldRecordKeepsSevenDays(t *testing.T) {
	if got := capProbeEvery(capProbeRecord{OK: true}); got != capProbeStale {
		t.Fatalf("a record with no interval: %s, want %s", got, capProbeStale)
	}
	now := time.Now()
	r := capProbeRecord{At: now.Add(-25 * time.Hour), OK: true, Interval: 24 * time.Hour}
	if !capProbeDueNow(r, true, now) {
		t.Fatal("a day and an hour after a day's interval: due")
	}
	r.At = now.Add(-time.Hour)
	if capProbeDueNow(r, true, now) {
		t.Fatal("an hour into a day's interval: not due")
	}
}

// Four successes in a row climb the ladder; a failure drops it to the
// bottom with its backoff, and the next success starts from the bottom.
func TestCapProbeStreakClimbsTheLadder(t *testing.T) {
	fresh(t)
	resetCapProbes()
	t.Cleanup(resetCapProbes)
	k := capProbeKey{"relay", "m"}
	want := []time.Duration{24 * time.Hour, 3 * 24 * time.Hour, 7 * 24 * time.Hour, 15 * 24 * time.Hour}
	for i, w := range want {
		capProbesDone(k, true, "T✓")
		r, ok := capProbeRecordOf(k.id, k.model)
		if !ok || !r.OK || r.Interval != w || r.Streak != i+1 {
			t.Fatalf("success %d: %+v", i+1, r)
		}
	}
	capProbesDone(k, false, "boom")
	r, _ := capProbeRecordOf(k.id, k.model)
	if r.OK || r.Interval != 24*time.Hour || r.Streak != 0 || r.Fails != 1 {
		t.Fatalf("after a failure: %+v", r)
	}
	capProbesDone(k, true, "T✓")
	r, _ = capProbeRecordOf(k.id, k.model)
	if r.Interval != 24*time.Hour || r.Streak != 1 {
		t.Fatalf("the success after a failure starts at the bottom: %+v", r)
	}
}

// Only a relay this computer added itself is swept: no preset's provider, no
// signed-in account's, no plugin's, not one turned off, and only with a key
// and models to ask.
func TestRelayProbesScope(t *testing.T) {
	cases := []struct {
		name string
		p    provider.Provider
		want bool
	}{
		{"a custom provider with a key", provider.Provider{ID: "relay", Key: "k", Chat: "http://r.test/v1", Models: []string{"m"}}, true},
		{"a preset's", provider.Provider{ID: "deepseek", Preset: "deepseek", Key: "k", Models: []string{"m"}}, false},
		{"a signed-in account's", provider.Provider{ID: "codex", Account: &provider.Account{}, Models: []string{"m"}}, false},
		{"turned off", provider.Provider{ID: "relay", Key: "k", Models: []string{"m"}, Off: true}, false},
		{"no key", provider.Provider{ID: "relay", Models: []string{"m"}}, false},
		{"no models", provider.Provider{ID: "relay", Key: "k"}, false},
	}
	for _, c := range cases {
		if got := relayProbes(c.p); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The day's first turn offers a relay's models to the queue, once each; a
// model asked today is not offered again, and one whose interval is up is.
func TestSweepOffersRelaysOnceADay(t *testing.T) {
	fresh(t)
	resetCapProbes()
	t.Cleanup(resetCapProbes)
	setAutoCapProbe(t, nil)
	capProbes.looping.Store(true)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k",
		Chat: "http://relay.test/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	// take empties the queue as the dispatcher does, and hands back what was
	// in it
	take := func() int {
		capProbes.Lock()
		defer capProbes.Unlock()
		n := len(capProbes.wait)
		capProbes.wait = nil
		capProbes.queued = map[capProbeKey]bool{}
		return n
	}
	now := time.Now()
	sweepRelayProbes(now)
	if n := take(); n != 2 {
		t.Fatalf("%d offered, want 2", n)
	}
	// both settled today: the same day's next sweep offers nothing
	capProbesDone(capProbeKey{"relay", "m1"}, true, "T✓")
	capProbesDone(capProbeKey{"relay", "m2"}, true, "T✓")
	sweepRelayProbes(now)
	if n := take(); n != 0 {
		t.Fatalf("%d offered again the same day, want 0", n)
	}
	// a day and an hour on, the day's interval is up: offered again
	sweepRelayProbes(now.Add(25 * time.Hour))
	if n := take(); n != 2 {
		t.Fatalf("%d offered the next day, want 2", n)
	}
}

// A score route weighs every model a vendor lists, but only a model the
// provider actually serves to agents may be offered to the background
// probe: one the user left unselected must not spend requests.
func TestCapProbeWantedOnlySelected(t *testing.T) {
	fresh(t)
	resetCapProbes()
	t.Cleanup(resetCapProbes)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k",
		Chat: "http://relay.test/v1", Models: []string{"on"}, Delisted: []string{"off"}}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if !capProbeWanted(*p, "on", time.Now()) {
		t.Fatal("a selected model was not wanted")
	}
	if capProbeWanted(*p, "off", time.Now()) {
		t.Fatal("an unselected model was wanted: a score route would spend requests on it")
	}
}
