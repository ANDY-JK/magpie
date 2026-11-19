package gateway

import (
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A provider's standing over the day, for the word its Providers row says
// and for the guardian a routing group may fall back on. The health score
// is routing's own signal, half forgotten in 30 minutes (health.go); this
// is the provider's 24h record, judged from the counters score_store.go
// keeps — pure statistics, nothing here moves a plan: it reads, and the
// row's word is all a user sees. settings.StabilityGuard gates it with
// the rebound it shares (the badge is its stated cost): with it off the
// rows say nothing and the counters count on.

const (
	// stabilityUnstable: a provider that failed more than a fifth of its
	// 24h attempts, or took two hard rests in the day.
	stabilityUnstable = "unstable"
	// stabilityWatching: a record that says neither of the other two.
	stabilityWatching = "watching"
	// stabilityStable: a day answered at stabilitySteady with no hard
	// rest, and no probe failing for it since one lifted its rest.
	stabilityStable = "stable"
)

// hardRest is how far off a rest must end to count against the provider's
// stability: a day out of quota or credit, a key its vendor refuses, a
// restriction, a verify — the rests restAfterMarked's word makes an hour
// or longer. A rate limit's minute to half hour, a proxy the user must
// start (no time set), a content filter and the request's own cut (By
// "off") are none of these.
const hardRest = time.Hour

// stabilityFails is the share of its attempts a provider may fail over
// the day: past a fifth it is unstable.
const stabilityFails = 0.20

// stabilityHardRests is how many hard rests in the day make a provider
// unstable whatever its rate answered.
const stabilityHardRests = 2

// stabilityEnough is how many 24h attempts a stable word needs: fewer is
// a record too short to judge, and it reads watching.
const stabilityEnough = 8

// stabilitySteady is the success rate a stable provider keeps.
const stabilitySteady = 0.98

// stableForGuardian is how long stable must have stood before a provider
// is fit to be a routing group's guardian (stableSince, score_store.go).
const stableForGuardian = 24 * time.Hour

// noteHardRest counts r, a rest restAfterMarked just made, among the
// provider's stability counters when it is a hard one: not off, and an
// hour or longer. It hangs off the return, not the request's path — one
// integer a rested failure adds.
func noteHardRest(r Rest, now time.Time) {
	if r.By == "off" || r.Key == "" || r.Until.Sub(now) < hardRest {
		return
	}
	scoreHardRest(providerOfScoreKey(r.Key), now)
}

// stabilityOfRecord is the word for one provider's 24h record, judged
// alone: unstable past stabilityFails of its attempts or
// stabilityHardRests hard rests, stable at stabilityEnough answers or
// more kept at stabilitySteady with no hard rest and no probe failing for
// it since one lifted its rest (the list answered and the requests
// didn't — the vendor is not through its outage yet), watching for the
// rest of the records, and nothing at all for one with none.
func stabilityOfRecord(attempts, fails, hardRests int, missed bool) string {
	switch {
	case attempts == 0 && hardRests == 0:
		return ""
	case hardRests >= stabilityHardRests || float64(fails) > float64(attempts)*stabilityFails:
		return stabilityUnstable
	case attempts >= stabilityEnough && hardRests == 0 && !missed &&
		float64(fails) <= float64(attempts)*(1-stabilitySteady):
		return stabilityStable
	}
	return stabilityWatching
}

// stabilityRank orders the words by strictness, "" loosest, so a set's
// row reads by its worst member as Health's Worst does.
func stabilityRank(w string) int {
	switch w {
	case stabilityUnstable:
		return 3
	case stabilityStable:
		return 2
	case stabilityWatching:
		return 1
	}
	return 0
}

// providerStability judges each provider of want (a row's set, usually
// one) from its counters and the probes' record of it, and keeps each
// one's stableSince: set when it first reads stable, kept while it does,
// gone when it doesn't. level is the strictest word among them; eligible
// says every provider with a record has stood stable stableForGuardian —
// fit to be a group's guardian. Judged when a row is read
// (ProviderHealth): the page's poll keeps the since fresh, and nothing
// here moves a plan.
func providerStability(want map[string]bool, now time.Time) (level string, eligible bool) {
	if !settings.Load().StabilityGuardOn() {
		return "", false // the badge is the guard's: off, the rows say nothing
	}
	type record struct{ attempts, fails, hardRests int }
	records := map[string]*record{}
	changed := false
	scoreCounters.Lock()
	for k, c := range scoreCounters.m {
		if counterDue(c, now) {
			delete(scoreCounters.m, k) // its window ran out: an empty window is no entry
			changed = true
			continue
		}
		id := providerOfScoreKey(k)
		if !want[id] {
			continue
		}
		r := records[id]
		if r == nil {
			r = &record{}
			records[id] = r
		}
		r.attempts += c.attempts
		r.fails += c.fails
		r.hardRests += c.hardRests
	}
	scoreCounters.Unlock()
	missed := make(map[string]bool, len(records))
	for id := range records {
		missed[id] = probeMissedFor(id)
	}
	eligible = true
	stableSince.Lock()
	for id, r := range records {
		w := stabilityOfRecord(r.attempts, r.fails, r.hardRests, missed[id])
		if w == stabilityStable {
			if since, ok := stableSince.m[id]; !ok || since.IsZero() {
				stableSince.m[id] = now
				changed = true
			}
		} else if _, ok := stableSince.m[id]; ok {
			delete(stableSince.m, id)
			changed = true
		}
		if stabilityRank(w) > stabilityRank(level) {
			level = w // the strictest word the set has
		}
		if since := stableSince.m[id]; since.IsZero() || now.Sub(since) < stableForGuardian {
			eligible = false
		}
	}
	stableSince.Unlock()
	if len(records) == 0 {
		eligible = false // none of the set has a record to stand on
	}
	if changed {
		markScores()
	}
	return level, eligible
}

// probeMissedFor says a probe has failed for one of id's rest keys since
// one lifted its rest. probeMissed itself moves a recent lift to a miss,
// which a judgment must not do — this reads the miss alone.
func probeMissedFor(id string) bool {
	restProbes.Lock()
	defer restProbes.Unlock()
	for k := range restProbes.missed {
		if providerOfScoreKey(k) == id {
			return true
		}
	}
	return false
}
