package gateway

import (
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// stabilityOfRecord is judged alone, at the edges its words turn at: the
// rate line, the two hard rests, the enough and the steady lines, and a
// probe failed for it since one lifted its rest.
func TestStabilityOfRecordJudgesTheDay(t *testing.T) {
	for _, c := range []struct {
		name            string
		attempts, fails int
		hardRests       int
		missed          bool
		want            string
	}{
		{"nothing asked of it", 0, 0, 0, false, ""},
		{"failing a third of the day", 30, 10, 0, false, stabilityUnstable},
		{"failing a tenth, too much to be steady", 20, 2, 0, false, stabilityWatching},
		{"two hard rests", 20, 0, 2, false, stabilityUnstable},
		{"one hard rest", 20, 0, 1, false, stabilityWatching},
		{"a day answered clean", 20, 0, 0, false, stabilityStable},
		{"a day answered clean, a probe failed after", 20, 0, 0, true, stabilityWatching},
		{"too short a record", 7, 0, 0, false, stabilityWatching},
		{"the shortest record that stands", 8, 0, 0, false, stabilityStable},
		{"the most a steady day may fail", 50, 1, 0, false, stabilityStable},
		{"one more failure than steady", 50, 2, 0, false, stabilityWatching},
	} {
		if got := stabilityOfRecord(c.attempts, c.fails, c.hardRests, c.missed); got != c.want {
			t.Errorf("%s: stabilityOfRecord(%d, %d, %d, %v) = %q, want %q",
				c.name, c.attempts, c.fails, c.hardRests, c.missed, got, c.want)
		}
	}
}

// A provider that reads stable has its since kept: fit to be a guardian
// only once it has stood stable a day, and gone the moment it doesn't
// read stable any more. One with no record says nothing at all.
func TestProviderStabilityKeepsTheStableSince(t *testing.T) {
	fresh(t)
	for i := 0; i < 20; i++ {
		noteID("st/m", true)
	}
	now := time.Now()
	level, eligible := providerStability(map[string]bool{"st": true}, now)
	if level != stabilityStable {
		t.Fatalf("20 clean answers read %q, want stable", level)
	}
	if eligible {
		t.Fatal("a provider stable this instant is already fit to be a guardian")
	}
	stableSince.Lock()
	if stableSince.m["st"].IsZero() {
		t.Fatal("the first stable word set no since")
	}
	// backdated past the line: fit
	stableSince.m["st"] = now.Add(-stableForGuardian - time.Hour)
	stableSince.Unlock()
	if _, eligible = providerStability(map[string]bool{"st": true}, now); !eligible {
		t.Fatal("a provider stable over a day is not fit to be a guardian")
	}
	// failing a third of the day: unstable, and the since is gone
	for i := 0; i < 30; i++ {
		noteID("st/m", false)
	}
	level, eligible = providerStability(map[string]bool{"st": true}, now)
	if level != stabilityUnstable || eligible {
		t.Fatalf("a third failed read %q eligible %v, want unstable, false", level, eligible)
	}
	stableSince.Lock()
	_, ok := stableSince.m["st"]
	stableSince.Unlock()
	if ok {
		t.Fatal("an unstable provider kept its since")
	}
	// nothing asked of it: no word, and no fit
	level, eligible = providerStability(map[string]bool{"quiet": true}, now)
	if level != "" || eligible {
		t.Fatalf("nothing asked of it read %q eligible %v, want none, false", level, eligible)
	}
}

// A probe failing for the provider since one lifted its rest holds the
// stable word back, and only for the provider it failed for.
func TestProviderStabilityHoldsBackWhileAProbeMissed(t *testing.T) {
	fresh(t)
	restProbes.Lock()
	restProbes.missed["ms/m"] = true
	restProbes.Unlock()
	t.Cleanup(func() {
		restProbes.Lock()
		delete(restProbes.missed, "ms/m")
		restProbes.Unlock()
	})
	for i := 0; i < 20; i++ {
		noteID("ms/m", true)
	}
	level, _ := providerStability(map[string]bool{"ms": true}, time.Now())
	if level != stabilityWatching {
		t.Fatalf("a day answered clean with a probe failed read %q, want watching", level)
	}
	// another provider's miss is not this one's
	for i := 0; i < 20; i++ {
		noteID("other/m", true)
	}
	if level, _ = providerStability(map[string]bool{"other": true}, time.Now()); level != stabilityStable {
		t.Fatalf("another provider's miss read %q, want stable", level)
	}
}

// The hard rests are the rests restAfterMarked's word makes an hour or
// longer: a day out of credit counts, while a rate limit resting its
// minute, a proxy the user must start and a content filter that rests
// nobody do not. Counted by the provider, whichever key the rest was, and
// two of them make the provider unstable whatever its answers said.
func TestHardRestsCountedAtTheirWord(t *testing.T) {
	fresh(t)
	s := New()
	key := keyedOpenAI(t)
	if r := s.restAfter(key, http.StatusPaymentRequired, http.Header{}, []byte(openAICreditsGone)); r.By != "credit" || time.Until(r.Until) < hardRest {
		t.Fatalf("fixture: the credit refusal rests %+v, want a day by credit", r)
	}
	assertHardRests(t, "openai", 1)
	// a rate limit resting its minute: no hard rest
	other := candidate{p: provider.Provider{ID: "openai"}, model: "gpt-y", rest: "openai#other"}
	if r := s.restAfter(other, http.StatusTooManyRequests, http.Header{"Retry-After": {"60"}}, []byte(`{"error":{"message":"rate limited"}}`)); r.By != "retry-after" {
		t.Fatalf("fixture: the rate limit rests by %s, want retry-after", r.By)
	}
	assertHardRests(t, "openai", 1)
	// a proxy that isn't listening rests nobody: no time set
	if r := s.restAfter(key, http.StatusBadGateway, http.Header{}, []byte("proxyconnect tcp: connection refused")); r.By != "cooldown" || !r.Until.IsZero() {
		t.Fatalf("fixture: the proxy failure rests %+v, want no time set", r)
	}
	assertHardRests(t, "openai", 1)
	// a content filter rests nobody (By off)
	if r := s.restAfter(key, http.StatusBadRequest, http.Header{}, []byte(`{"error":{"code":"content_policy_rejected","message":"This request was blocked by the usage policy check"}}`)); r.By != "off" {
		t.Fatalf("fixture: the policy refusal rests by %s, want off", r.By)
	}
	assertHardRests(t, "openai", 1)
	// the second day out: two, and unstable for them
	if r := s.restAfter(key, http.StatusPaymentRequired, http.Header{}, []byte(openAICreditsGone)); r.By != "credit" {
		t.Fatalf("fixture: the second refusal rests by %s, want credit", r.By)
	}
	assertHardRests(t, "openai", 2)
	if level, _ := providerStability(map[string]bool{"openai": true}, time.Now()); level != stabilityUnstable {
		t.Fatalf("two hard rests read %q, want unstable", level)
	}
}

// assertHardRests reads the provider's counter's hard rests.
func assertHardRests(t *testing.T, id string, want int) {
	t.Helper()
	scoreCounters.Lock()
	defer scoreCounters.Unlock()
	if got := scoreCounters.m[id].hardRests; got != want {
		t.Fatalf("%s's hard rests are %d, want %d", id, got, want)
	}
}

// The row says the standing: unstable, watching or stable, and nothing
// for one with no record — and nothing at all with the guard off, the
// badge being its stated cost.
func TestProviderHealthSaysTheStability(t *testing.T) {
	fresh(t)
	for i := 0; i < 20; i++ {
		noteID("ph/m", true)
	}
	if h := ProviderHealth([]string{"ph"}); h.Stability != stabilityStable {
		t.Fatalf("20 clean answers read %q, want stable", h.Stability)
	}
	if h := ProviderHealth([]string{"quiet"}); h.Stability != "" {
		t.Fatalf("nothing asked of it read %q, want nothing", h.Stability)
	}
	for i := 0; i < 10; i++ {
		noteID("ph/m", false)
	}
	if h := ProviderHealth([]string{"ph"}); h.Stability != stabilityUnstable {
		t.Fatalf("a third failed read %q, want unstable", h.Stability)
	}
	off := false
	st := settings.Load()
	st.StabilityGuard = &off
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if h := ProviderHealth([]string{"ph"}); h.Stability != "" {
		t.Fatalf("with the guard off the row read %q, want nothing", h.Stability)
	}
}
