package usageapi

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// rankCase is one provider of a ranking test: what its calls were like, and
// how many days of the period they spread over.
type rankCase struct {
	id       string
	name     string
	calls    int
	failed   int
	retried  int // of the calls that answered, how many took a try that failed
	timed    int // of the calls that answered, how many a session file timed
	ttft     int64
	out      int // each timed call's answer tokens
	ms       int64
	days     int
	accounts []string
	hidden   bool
	deleted  bool
}

// rankHome gives the test a home of its own and holds the clock, so the
// usage log and the providers it reads are the ones it wrote itself. Every
// folder the code reads is moved: testenv.SetHome leaves XDG_CONFIG_HOME,
// which a package-wide TestMain sets once, so the whole package would share
// one usage.jsonl.
func rankHome(t *testing.T) time.Time {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(key, home)
	}
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.Local)
	old := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = old })
	// the user's own session files, or one another test left, are no part
	// of what this test wrote
	oldLogs := usage.LogCalls
	usage.LogCalls = nil
	t.Cleanup(func() { usage.LogCalls = oldLogs })
	return now
}

// rankLog writes one provider's calls into the test's usage log, spread over
// its days up to now: day 0 is now's, day n is n days before it, so a
// provider of rankCase.days days answers on that many different days.
func rankLog(t *testing.T, c rankCase) {
	t.Helper()
	now := usage.Clock()
	share := func(i, of int) int { return i * of / max(1, c.calls) }
	for i := 0; i < c.calls; i++ {
		at := now.Add(-time.Duration(share(i, c.days)) * 24 * time.Hour)
		r := usage.Record{Time: at, Agent: "codex", Provider: c.id, Model: "m-" + c.id, Input: 100, Output: 50, Status: 200}
		if i < c.failed {
			r.Status, r.Error, r.ErrType = 429, "rate limit", "rate_limit_error"
		} else if i < c.failed+c.retried {
			r.Tries = 2 // answered, but a try failed first
		}
		if i >= c.failed && i < c.failed+c.timed {
			r.TTFT, r.Output, r.Millis = c.ttft, c.out, c.ms
		}
		if len(c.accounts) > 0 {
			r.ProviderAccount = c.accounts[i%len(c.accounts)]
		}
		usage.Append(r)
	}
}

func saveProvider(t *testing.T, c rankCase) {
	t.Helper()
	p := provider.Provider{ID: c.id, Name: c.name, Key: "k-" + c.id, Chat: "http://127.0.0.1:1/v1", Models: []string{"m-" + c.id}, Hidden: c.hidden}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if c.deleted {
		if err := provider.Delete(c.id); err != nil {
			t.Fatal(err)
		}
	}
}

func rankFixtures(t *testing.T, cases ...rankCase) []provider.Provider {
	t.Helper()
	for _, c := range cases {
		saveProvider(t, c)
		rankLog(t, c)
	}
	return provider.All()
}

func rankEntry(t *testing.T, r Ranking, id string) RankEntry {
	t.Helper()
	for _, e := range r.Providers {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("%s is not ranked: %+v", id, r)
	return RankEntry{}
}

func rankPartMap(parts []RankPart) map[string]RankPart {
	out := map[string]RankPart{}
	for _, p := range parts {
		out[p.Key] = p
	}
	return out
}

// rankHasTag is whether the tags carry key: the fidelity's word is what a
// caller looks for, not its tone.
func rankHasTag(tags []RankTag, key string) bool {
	for _, tag := range tags {
		if tag.Key == key {
			return true
		}
	}
	return false
}

func rankCauseKeys(r RankEntry) []string {
	out := []string{}
	for _, c := range r.Causes {
		out = append(out, c.Key)
	}
	return out
}

// The ranking reads only the gateway's own calls: a row from an agent's
// session file, one a client reported, a request the gateway turned away
// itself, a probe, and one of an unknown provider are none of its business,
// and none of them can put a provider in the ranking.
func TestRankIgnoresOtherSources(t *testing.T) {
	now := rankHome(t)
	for i := 0; i < RankMinCalls; i++ {
		at := now.Add(-time.Duration(i) * time.Minute)
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "gone", Model: "m", Input: 10, Output: 1})
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "reported", Model: "m", Input: 10, Output: 1, Source: usage.SourceReported})
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "rejected", Model: "m", Input: 10, Output: 1, Status: 401, Rejected: true})
		usage.Append(usage.Record{Time: at, Agent: "magpie", Provider: "probe", Model: "m", Input: 10, Output: 1, Source: usage.SourceProbe})
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: usage.UnknownProvider, Model: "m", Input: 10, Output: 1})
	}
	// an agent's own session file is a call someone else made
	session := make([]sessions.Call, 0, RankMinCalls)
	for i := 0; i < RankMinCalls; i++ {
		session = append(session, sessions.Call{
			Time:   now.Add(-48 * time.Hour).Add(time.Duration(i) * time.Minute),
			Agent:  "claude",
			Model:  "session-model",
			Tokens: sessions.Tokens{Input: 7, Output: 3},
		})
	}
	usage.LogCalls = func(time.Time) []sessions.Call { return session }
	r := Rank(usage.All, provider.All(), time.Local)
	if len(r.Providers) != 1 || r.Providers[0].ID != "gone" {
		t.Fatalf("ranked: %+v", r.Providers)
	}
	if e := r.Providers[0]; e.Calls != RankMinCalls || e.Name != "gone" {
		t.Fatalf("the gateway's provider: %+v", e)
	}
	if len(r.Thin) != 0 || len(r.Gone) != 0 {
		t.Fatalf("thin %+v gone %+v", r.Thin, r.Gone)
	}
}

// A provider with fewer than RankMinCalls of its own is left out of the
// ranking, but one whose every row was a try handed on to another is named
// even so: its refusals are what made those requests retry.
func TestRankThinUnlessHandedOn(t *testing.T) {
	now := rankHome(t)
	for i := 0; i < RankMinCalls-1; i++ {
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "thin", Model: "m", Input: 10, Output: 1})
	}
	for i := 0; i < RankMinCalls; i++ {
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "failing", Model: "m", Input: 10, Output: 1, Status: 500, Error: "upstream", HandedOn: true})
	}
	r := Rank(usage.All, provider.All(), time.Local)
	if len(r.Providers) != 1 || r.Providers[0].ID != "failing" {
		t.Fatalf("ranked: %+v", r.Providers)
	}
	if len(r.Thin) != 1 || r.Thin[0].ID != "thin" {
		t.Fatalf("thin: %+v", r.Thin)
	}
	e := r.Providers[0]
	if e.Calls != 0 { // a handed-on try is no request of its own
		t.Fatalf("its calls: %+v", e.Totals)
	}
	if len(rankCauseKeys(e)) != 1 || rankCauseKeys(e)[0] != "upstream" {
		t.Fatalf("its causes: %+v", e.Causes)
	}
}

// The four parts, and what fills them: a provider every one of whose calls
// failed scores nothing served, and one whose every request took a try that
// failed first scores nothing stood. A reply no session file timed leaves
// the two pace parts untold, folded into the two that can be told.
func TestRankParts(t *testing.T) {
	rankHome(t)
	all := rankFixtures(t,
		rankCase{id: "good", name: "Good", calls: 20, timed: 20, ttft: 300, out: 1000, ms: 5000, days: 1},
		rankCase{id: "bad", name: "Bad", calls: 20, failed: 20, days: 1},
		rankCase{id: "retry", name: "Retry", calls: 20, retried: 20, days: 1},
		rankCase{id: "untimed", name: "Untimed", calls: 20, days: 1},
	)
	r := Rank(usage.All, all, time.Local)
	parts := func(id string) map[string]RankPart { return rankPartMap(rankEntry(t, r, id).Parts) }
	good, bad, retry, untimed := parts("good"), parts("bad"), parts("retry"), parts("untimed")
	if good["served"].Points != 30 || good["stood"].Points != 20 {
		t.Fatalf("a clean provider: %+v", good)
	}
	// the fastest provider of the period holds the pace: the good one's own
	// speed is the period's, so it gets its full fast part
	if good["fast"].Points != 20 || good["soon"].Points != 15 {
		t.Fatalf("the period's fastest: %+v", good)
	}
	// the recent window holds enough calls and fails none: freshness full
	if good["fresh"].Points != 15 {
		t.Fatalf("a clean provider's freshness: %+v", good)
	}
	// nothing timed: served and stood are each out of 50, and a provider
	// every one of whose calls failed keeps only what it stood
	if bad["served"].Points != 0 || bad["served"].Most != 50 {
		t.Fatalf("every call failed: %+v", bad)
	}
	if bad["stood"].Points != 20 || bad["stood"].Most != 50 {
		t.Fatalf("every call failed, its stood part: %+v", bad)
	}
	if retry["served"].Points != 30 || retry["stood"].Points != 0 {
		t.Fatalf("every request retried: %+v", retry)
	}
	if _, ok := untimed["fast"]; ok {
		t.Fatalf("an untimed provider has a pace part: %+v", untimed)
	}
	if untimed["served"].Most != 50 || untimed["served"].Points != 30 || untimed["stood"].Points != 20 {
		t.Fatalf("the folded parts: %+v", untimed)
	}
	if _, ok := untimed["fresh"]; ok {
		t.Fatalf("an untimed provider folded freshness, not shown apart: %+v", untimed)
	}
	if _, ok := bad["fast"]; ok {
		t.Fatalf("a provider with nothing timed has a pace part: %+v", bad)
	}
}

// A provider's models are ranked on their own, so one bad model of an
// otherwise good provider is told apart from a provider whose every model
// is bad. A model's pace is its own, held against the period's fastest
// model and never the fastest provider's: the bad model here is marked down
// for failing, not for pace — its timed replies wrote at the speed of the
// period's fastest model, which is its own, so its fast part is full where
// its served part is nothing.
func TestRankModelsApart(t *testing.T) {
	now := rankHome(t)
	saveProvider(t, rankCase{id: "mixed", name: "Mixed"})
	for i := 0; i < 12; i++ {
		answered := usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "mixed", Model: "good-model", Input: 100, Output: 50, Status: 200, TTFT: 300, Millis: 5000}
		usage.Append(answered)
		bad := usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "mixed", Model: "bad-model", Input: 100, Output: 50, Status: 200, TTFT: 300, Millis: 5000}
		if i < 6 {
			bad.Status, bad.Error, bad.ErrType = 429, "rate limit", "rate_limit_error"
			bad.TTFT, bad.Millis = 0, 0
		}
		usage.Append(bad)
	}
	usage.Append(usage.Record{Time: now, Agent: "codex", Provider: "mixed", Model: "once", Input: 100, Output: 50, Status: 200})
	r := Rank(usage.All, provider.All(), time.Local)
	e := rankEntry(t, r, "mixed")
	if len(e.Models) != 2 {
		t.Fatalf("models: %+v", e.Models)
	}
	if e.Models[0].Model != "good-model" || e.Models[0].Score <= e.Models[1].Score {
		t.Fatalf("the best first: %+v", e.Models)
	}
	for _, m := range e.Models {
		keys := []string{}
		for _, p := range m.Parts {
			keys = append(keys, p.Key)
		}
		if !slices.Equal(keys, []string{"served", "stood", "fast", "soon", "fresh"}) {
			t.Fatalf("%s's part keys: %v", m.Model, keys)
		}
	}
	// a model's pace is its own, held against the period's fastest model:
	// both timed models wrote at the same speed and waited the same, so
	// both pace parts are full — the bad one is marked down for failing,
	// not for pace, and its fast part is not its served again
	good, bad := rankPartMap(e.Models[0].Parts), rankPartMap(e.Models[1].Parts)
	if good["fast"].Points != 20 || good["soon"].Points != 15 {
		t.Fatalf("the fastest model's pace: %+v", good)
	}
	if bad["fast"].Points != 20 || bad["soon"].Points != 15 {
		t.Fatalf("the bad model's pace is not its own: %+v", bad)
	}
	if bad["served"].Points != 0 || bad["stood"].Points != 20 {
		t.Fatalf("the bad model's own parts: %+v", bad)
	}
	// a model with one call says nothing
	for _, m := range e.Models {
		if m.Model == "once" {
			t.Fatalf("a one-call model is ranked: %+v", m)
		}
	}
	if e.Models[0].Grade == "" || e.Models[1].Grade == "" {
		t.Fatalf("grades: %+v", e.Models)
	}
}

// A model's pace parts are its own samples: its timed replies' speed and
// first-token wait held against the period's fastest model, not a copy of
// what it served and stood. An equally clean but slower model stands behind
// the fast one, and a model whose replies nothing timed is not marked down
// for pace it cannot tell — its two pace parts are folded into the two that
// can be told, as any group's are. The same holds in the standings, where a
// model's pace is its merged one.
func TestRankModelPace(t *testing.T) {
	now := rankHome(t)
	saveProvider(t, rankCase{id: "pace", name: "Pace"})
	for i := 0; i < 12; i++ {
		at := now.Add(-time.Duration(i) * time.Minute)
		// the period's fastest model: 500 tokens over a 5s window, 200ms
		// to the first token
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "pace", Model: "quick", Input: 100, Output: 500, Status: 200, TTFT: 200, Millis: 5200})
		// as clean as quick, a fifth its speed and ten times its wait
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "pace", Model: "slow", Input: 100, Output: 400, Status: 200, TTFT: 2000, Millis: 22000})
		// clean too, but no session timing: nothing to hold a pace against
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "pace", Model: "blank", Input: 100, Output: 50, Status: 200})
	}
	r := Rank(usage.All, provider.All(), time.Local)
	e := rankEntry(t, r, "pace")
	rows := map[string]RankModel{}
	for _, m := range e.Models {
		rows[m.Model] = m
	}
	if len(rows) != 3 {
		t.Fatalf("the provider's models: %+v", e.Models)
	}
	quick, slow, blank := rankPartMap(rows["quick"].Parts), rankPartMap(rows["slow"].Parts), rankPartMap(rows["blank"].Parts)
	// quick is the fastest model of the period, so its pace is full
	if quick["fast"].Points != 20 || quick["soon"].Points != 15 {
		t.Fatalf("the fastest model's pace: %+v", quick)
	}
	// slow is held against quick: a fifth of its speed is a fifth of the
	// fast part, and a wait ten times the shortest is out of the soon part
	// whole — not the served and stood it also earned
	if slow["fast"].Points != 4 || slow["fast"].Most != 20 {
		t.Fatalf("the slow model's fast part: %+v", slow)
	}
	if slow["soon"].Points != 0 || slow["soon"].Most != 15 {
		t.Fatalf("the slow model's soon part: %+v", slow)
	}
	if slow["served"].Points != 30 || slow["stood"].Points != 20 {
		t.Fatalf("the slow model's own parts: %+v", slow)
	}
	// nothing timed: the pace is folded, told by no fast or soon part
	if _, ok := blank["fast"]; ok {
		t.Fatalf("an untimed model has a pace part: %+v", blank)
	}
	if blank["served"].Most != 50 || blank["stood"].Most != 50 {
		t.Fatalf("the untimed model's folded parts: %+v", blank)
	}
	// the slow model stands behind the fast one under its provider
	if rows["slow"].Score >= rows["quick"].Score {
		t.Fatalf("the slow model is not behind: %+v", e.Models)
	}
	// the standings say the same: quick's pace full, slow's held against it,
	// blank's folded, and slow behind quick
	at := map[string]RankedModel{}
	for _, m := range r.Models {
		at[m.Model] = m
	}
	if len(at) != 3 {
		t.Fatalf("the standings: %+v", r.Models)
	}
	if q, s := at["quick"], at["slow"]; q.Parts == nil || s.Parts == nil {
		t.Fatalf("a standing without parts: %+v %+v", q, s)
	} else if rankPartMap(q.Parts)["fast"].Points != 20 || rankPartMap(s.Parts)["fast"].Points != 4 {
		t.Fatalf("the standings' fast parts: %+v %+v", q.Parts, s.Parts)
	} else if rankPartMap(s.Parts)["soon"].Points != 0 {
		t.Fatalf("the standing's soon part: %+v", s.Parts)
	} else if s.Score >= q.Score {
		t.Fatalf("the slow standing is not behind: %+v", r.Models)
	}
	if _, ok := rankPartMap(at["blank"].Parts)["fast"]; ok {
		t.Fatalf("an untimed standing has a pace part: %+v", at["blank"])
	}
}

// A provider is named for removal only after long use that is still bad:
// enough days and requests, and over rankDropShare of them failing both over
// the whole period and in its last rankRecentDays days. A provider that was
// bad a month ago and has answered since is not named.
func TestRankDropNeedsLongAndStillBad(t *testing.T) {
	now := rankHome(t)
	all := rankFixtures(t,
		// long, many, and still failing now
		rankCase{id: "drop", name: "Drop", calls: rankDropCalls, failed: rankDropCalls / 2, days: rankDropDays + 1},
		// long and many, but its failures are all a month old
		rankCase{id: "healed", name: "Healed", calls: rankDropCalls, failed: 0, days: rankDropDays + 1},
		// long and many, a bad patch early and clean since
		rankCase{id: "patch", name: "Patch", calls: rankDropCalls, failed: 0, days: rankDropDays + 1},
		// bad, but not long enough
		rankCase{id: "young", name: "Young", calls: rankDropCalls, failed: rankDropCalls / 2, days: 2},
	)
	// the healed and patch ones: their failures before the recent window
	for _, id := range []string{"healed", "patch"} {
		for i := 0; i < rankDropCalls/2; i++ {
			usage.Append(usage.Record{Time: now.Add(-time.Duration(rankRecentDays+3) * 24 * time.Hour), Agent: "codex", Provider: id, Model: "m-" + id, Input: 100, Output: 1, Status: 500, Error: "upstream"})
		}
	}
	r := Rank(usage.All, all, time.Local)
	drops := map[string]bool{}
	for _, id := range r.Drops {
		drops[id] = true
	}
	if !drops["drop"] {
		t.Fatalf("the still-failing one is not named: %+v", r.Drops)
	}
	for _, id := range []string{"healed", "patch", "young"} {
		if drops[id] {
			t.Fatalf("%s is named for removal: %+v", id, r.Drops)
		}
	}
	if e := rankEntry(t, r, "drop"); !e.Drop || e.RecentCalls == 0 || e.Days < rankDropDays {
		t.Fatalf("the drop's detail: %+v", e)
	}
}

// A failure the gateway already handled — a vendor's maintenance notice, a
// plugin's cut — is not the model's doing: it is left out of served with the
// call it failed (rankParts). The failing tag and the removal advice
// read the same rate, so a provider used long enough with a quarter of its
// calls failing that way is neither tagged failing nor named for removal,
// and its causes still say what the gateway handled. Without that, 120 calls
// with 30 notices read as a provider that fails a quarter of its calls.
func TestRankHandledFailuresAreNoFailingTagNorDrop(t *testing.T) {
	for _, c := range []struct {
		name    string
		status  int
		errType string
		msg     string
		cause   string
	}{
		{"a vendor's maintenance notice", 502, "", "temporarily unavailable", "notice"},
		{"a plugin's cut", 502, "text_tool_call", "something", "cut"},
	} {
		t.Run(c.name, func(t *testing.T) {
			now := rankHome(t)
			id := "graceful-" + c.cause
			saveProvider(t, rankCase{id: id, name: "Graceful"})
			for i := 0; i < 120; i++ {
				// over rankDropDays days, so the long-use gate is met
				r := usage.Record{Time: now.Add(-time.Duration(i*rankDropDays/120) * 24 * time.Hour), Agent: "codex", Provider: id, Model: "m", Input: 100, Output: 50, Status: 200, TTFT: 300, Millis: 5000}
				if i < 30 {
					r.Status, r.ErrType, r.Error = c.status, c.errType, c.msg
					r.TTFT, r.Millis = 0, 0
				}
				usage.Append(r)
			}
			r := Rank(usage.All, provider.All(), time.Local)
			e := rankEntry(t, r, id)
			if e.Calls != 120 || e.Errors != 30 {
				t.Fatalf("the fixture's totals: %+v", e.Totals)
			}
			if e.Drop {
				t.Fatalf("a provider whose failures were all the gateway's to handle is named for removal: %+v", e)
			}
			for _, d := range r.Drops {
				if d == id {
					t.Fatalf("it is in the removal list: %+v", r.Drops)
				}
			}
			for _, tag := range e.Tags {
				if tag.Key == "failing" {
					t.Fatalf("it is tagged still failing: %+v", e.Tags)
				}
			}
			if served := rankPartMap(e.Parts)["served"]; served.Points != 30 || served.Most != 30 {
				t.Fatalf("its served part holds the handled failures against it: %+v", served)
			}
			if len(e.Causes) != 1 || e.Causes[0].Key != c.cause || e.Causes[0].Count != 30 {
				t.Fatalf("what the gateway handled is no longer named: %+v", e.Causes)
			}
		})
	}
}

// A try handed on is already no call and no error of the provider
// (usage.Totals.count), so its cut is not grace taken off the rate again:
// with 200 own calls, half failing, beside 180 handed-on cuts, the provider
// stays failing (0.5) and is named for removal. Counting the handed-on
// cuts as grace too made the rate negative — a provider tagged `steady`
// and saved from removal that the user should look at.
func TestRankHandedOnCutsMaskNoOwnFailures(t *testing.T) {
	now := rankHome(t)
	saveProvider(t, rankCase{id: "half", name: "Half"})
	for i := 0; i < 200; i++ {
		at := now.Add(-time.Duration(i*20/200) * 24 * time.Hour)
		r := usage.Record{Time: at, Agent: "codex", Provider: "half", Model: "m-half", Input: 100, Output: 50, Status: 200, TTFT: 300, Millis: 5000}
		if i%2 == 0 {
			r.Status, r.Error, r.Output, r.TTFT, r.Millis = 502, "upstream", 0, 0, 0
		}
		usage.Append(r)
	}
	for i := 0; i < 180; i++ {
		at := now.Add(-time.Duration(i*20/180) * 24 * time.Hour)
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "half", Model: "m-half", Input: 100, Status: 502, ErrType: "text_tool_call", Error: "something", HandedOn: true})
	}
	r := Rank(usage.All, provider.All(), time.Local)
	e := rankEntry(t, r, "half")
	if e.Calls != 200 || e.Errors != 100 {
		t.Fatalf("the fixture's totals: %+v", e.Totals)
	}
	if !e.Drop {
		t.Fatalf("a provider failing half its own calls is not named for removal: %+v", e)
	}
	var failing, steady bool
	for _, tag := range e.Tags {
		switch tag.Key {
		case "failing":
			failing = true
			if tag.Value < 0.49 || tag.Value > 0.51 {
				t.Fatalf("the failing tag's rate: %+v", tag)
			}
		case "steady":
			steady = true
		}
	}
	if steady || !failing {
		t.Fatalf("the handed-on cuts masked its own failures: %+v", e.Tags)
	}
}

// A provider still set up and not hidden can be removed from the tab; one
// the user took off the Providers page is hidden, and a deleted one is kept
// in the ranking but never offered again. A deleted provider with too few
// calls to rank yet still says it is gone.
func TestRankRemovableAndGone(t *testing.T) {
	rankHome(t)
	all := rankFixtures(t,
		rankCase{id: "live", name: "Live", calls: RankMinCalls, days: 1},
		rankCase{id: "quiet", name: "Quiet", calls: RankMinCalls, days: 1, hidden: true},
		rankCase{id: "gone", name: "Gone", calls: RankMinCalls, days: 1, deleted: true},
		rankCase{id: "faint", name: "Faint", calls: 1, days: 1, deleted: true},
	)
	r := Rank(usage.All, all, time.Local)
	if e := rankEntry(t, r, "live"); !e.Removable || e.Removed != nil {
		t.Fatalf("a provider still set up: %+v", e)
	}
	if e := rankEntry(t, r, "quiet"); e.Removable {
		t.Fatalf("a hidden provider is offered for removal: %+v", e)
	}
	gone := rankEntry(t, r, "gone")
	if gone.Removable || gone.Removed == nil {
		t.Fatalf("a deleted provider: %+v", gone)
	}
	if len(r.Gone) != 1 || r.Gone[0].ID != "faint" {
		t.Fatalf("gone: %+v", r.Gone)
	}
}

// The ranking is read in the reader's zone: a provider whose calls cross
// midnight UTC still answers on one day of a UTC+8 reader, and the recent
// window is the last rankRecentDays days of that reader's period.
func TestRankReadsInZone(t *testing.T) {
	rankHome(t)
	saveProvider(t, rankCase{id: "zoned", name: "Zoned"})
	zone := time.FixedZone("UTC+8", 8*60*60)
	// 2026-11-04 23:30 in the reader's zone is 15:30 UTC, the day before
	at := time.Date(2026, 11, 4, 23, 30, 0, 0, zone)
	for i := 0; i < RankMinCalls; i++ {
		usage.Append(usage.Record{Time: at.Add(time.Duration(i) * time.Minute), Agent: "codex", Provider: "zoned", Model: "m", Input: 100, Output: 50, Status: 200})
	}
	r := Rank(usage.All, provider.All(), zone)
	e := rankEntry(t, r, "zoned")
	if e.Days != 1 {
		t.Fatalf("days in the reader's zone: %+v", e)
	}
	if e.First.IsZero() || e.Last.IsZero() {
		t.Fatalf("its first and last: %+v", e)
	}
}

// The ranking is JSON the tab reads, and its words are the page's own: a
// cause's key names a word the page translates, never the vendor's type.
func TestRankJSONWords(t *testing.T) {
	rankHome(t)
	all := rankFixtures(t, rankCase{id: "mixed", name: "Mixed", calls: RankMinCalls * 2, failed: RankMinCalls, days: 1, accounts: []string{"a@example.com", "b@example.com"}})
	r := Rank(usage.All, all, time.Local)
	e := rankEntry(t, r, "mixed")
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range append(rankCauseKeys(e), "rate_limit") {
		if !isRankWord(key) {
			t.Fatalf("a cause's key %q is not one the page says", key)
		}
	}
	for _, p := range e.Parts {
		if !isRankWord(p.Key) {
			t.Fatalf("a part's key %q is not one the page says", p.Key)
		}
	}
	for _, a := range e.Accounts {
		if a == "" {
			t.Fatalf("an empty account: %s", b)
		}
	}
	if len(e.Accounts) != 2 {
		t.Fatalf("accounts: %+v", e.Accounts)
	}
	if r.Tier.Needs != RankMinCalls || r.Tier.Still != rankRecentDays {
		t.Fatalf("tier: %+v", r.Tier)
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

// The standings are one row a model over the providers that served it: the
// same model two providers served is two modelAt shares and one row here,
// its totals their sum, the gate held to the merged calls — each provider
// alone served too little to rank the model, summed they serve enough — and
// a model served too little all round is not there.
func TestRankModelStandingsMergeProviders(t *testing.T) {
	now := rankHome(t)
	saveProvider(t, rankCase{id: "one", name: "One"})
	saveProvider(t, rankCase{id: "two", name: "Two"})
	for i := 0; i < RankMinCalls-2; i++ { // three each, under the gate alone
		at := now.Add(-time.Duration(i) * time.Minute)
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "one", Model: "shared", Input: 100, Output: 50, Status: 200})
		usage.Append(usage.Record{Time: at, Agent: "codex", Provider: "two", Model: "shared", Input: 100, Output: 50, Status: 200})
	}
	usage.Append(usage.Record{Time: now, Agent: "codex", Provider: "one", Model: "tiny", Input: 100, Output: 50, Status: 200})
	r := Rank(usage.All, provider.All(), time.Local)
	if len(r.Models) != 1 || r.Models[0].Model != "shared" {
		t.Fatalf("standings: %+v", r.Models)
	}
	m := r.Models[0]
	if m.Calls != 2*(RankMinCalls-2) || m.Input != 2*(RankMinCalls-2)*100 {
		t.Fatalf("the merged totals: %+v", m.Totals)
	}
	if !slices.Equal(m.Providers, []string{"one", "two"}) {
		t.Fatalf("the providers that served it: %+v", m.Providers)
	}
	if len(m.At) != 2 || m.At[0].At != "one" || m.At[0].Calls != RankMinCalls-2 || m.At[1].At != "two" {
		t.Fatalf("the shares it was merged from: %+v", m.At)
	}
	// nothing timed: a model's pace is its served and stood again, folded
	// into the two that can be told, as any model row's is
	if m.Score != 50 || m.Grade != "D" {
		t.Fatalf("the standing's score: %d (%s)", m.Score, m.Grade)
	}
}

// The standings and the per-provider model rows are named by what the user
// calls the model (provider.ModelName): a standing by the name of the
// provider that served it most, a split share by its own provider's, and a
// model no name was given by its id. The best score stands first, and a
// standing's causes are its shares' summed.
func TestRankStandingsShowTheirNames(t *testing.T) {
	rankHome(t)
	s := settings.Load()
	s.ModelNames = map[string]string{"one/shared": "Shared", "two/shared": "Shared 2"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	saveProvider(t, rankCase{id: "one", name: "One"})
	saveProvider(t, rankCase{id: "two", name: "Two"})
	for i := 0; i < 7; i++ { // one served it more, so the name is one's
		usage.Append(usage.Record{Time: usage.Clock().Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "one", Model: "shared", Input: 100, Output: 50, Status: 200})
	}
	for i := 0; i < 5; i++ {
		usage.Append(usage.Record{Time: usage.Clock().Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "two", Model: "shared", Input: 100, Output: 50, Status: 200})
	}
	for i := 0; i < 6; i++ { // a failing model of one's, to stand below
		r := usage.Record{Time: usage.Clock().Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "one", Model: "flaky", Input: 100, Output: 50}
		if i < 3 {
			r.Status, r.Error, r.ErrType = 429, "rate limit", "rate_limit_error"
		} else {
			r.Status = 200
		}
		usage.Append(r)
	}
	all := provider.All()
	r := Rank(usage.All, all, time.Local)
	if len(r.Models) != 2 {
		t.Fatalf("standings: %+v", r.Models)
	}
	first, second := r.Models[0], r.Models[1]
	if first.Model != "shared" || first.Score <= second.Score {
		t.Fatalf("the best score first: %+v", r.Models)
	}
	if first.Name != "Shared" || first.Providers[0] != "one" {
		t.Fatalf("named by the bigger share: %q by %+v", first.Name, first.Providers)
	}
	if first.At[1].Name != "Shared 2" {
		t.Fatalf("a share named by its own provider: %+v", first.At[1])
	}
	if len(second.Causes) != 1 || second.Causes[0].Key != "rate_limit" || second.Causes[0].Count != 3 {
		t.Fatalf("the standing's causes: %+v", second.Causes)
	}
	// the provider's own model rows carry the name too, an unnamed model none
	e := rankEntry(t, r, "one")
	if len(e.Models) != 2 || e.Models[0].Name != "Shared" || e.Models[1].Name != "" {
		t.Fatalf("one's model rows: %+v", e.Models)
	}
	if two := rankEntry(t, r, "two"); len(two.Models) != 1 || two.Models[0].Name != "Shared 2" {
		t.Fatalf("two's model rows: %+v", two.Models)
	}
}

// rankWorked is how many rankings have been worked out, for the tests.
func rankWorked() int {
	ranks.Lock()
	defer ranks.Unlock()
	return ranks.worked
}

// The page's ranking tab asks every few seconds over an unchanged log: one
// version is worked out once, and the next asks are answered with it, not by
// rebuilding the period's rows again (P1-8, perf-1).
func TestRankCacheServesOneLogVersionOnce(t *testing.T) {
	rankHome(t)
	all := rankFixtures(t, rankCase{id: "relay", name: "Relay", calls: RankMinCalls * 2, timed: 10, ttft: 300, out: 1000, ms: 5000, days: 1})
	before := rankWorked()
	first := Rank(usage.Today, all, time.Local)
	second := Rank(usage.Today, all, time.Local)
	if got := rankWorked() - before; got != 1 {
		t.Fatalf("an unchanged log was ranked %d times, want 1: the page asks every 5 s", got)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("the kept answer differs from the worked out one:\n%+v\n%+v", first, second)
	}
	if first.LogVersion == 0 || second.LogVersion != first.LogVersion {
		t.Fatalf("the log version of each answer: %d then %d", first.LogVersion, second.LogVersion)
	}
}

// A call written to the log makes the next ask work the ranking out again:
// the kept answer is not served over a log that grew.
func TestRankCacheReadsAgainWhenTheLogGrows(t *testing.T) {
	now := rankHome(t)
	all := rankFixtures(t, rankCase{id: "relay", name: "Relay", calls: RankMinCalls, days: 1})
	first := Rank(usage.Today, all, time.Local)
	usage.Append(usage.Record{Time: now, Agent: "codex", Provider: "relay", Model: "m-relay", Input: 100, Output: 50, Status: 200})
	second := Rank(usage.Today, all, time.Local)
	was, nowEntry := rankEntry(t, first, "relay"), rankEntry(t, second, "relay")
	if nowEntry.Calls != was.Calls+1 {
		t.Fatalf("the ranking kept %d calls after one more was written, want %d", nowEntry.Calls, was.Calls+1)
	}
	if second.LogVersion <= first.LogVersion {
		t.Fatalf("the log grew but its version stayed %d", first.LogVersion)
	}
}

// A price changed since the answer was kept is read again: the ranking's
// cost follows the price in force now, as the ledger's does.
func TestRankCacheReadsAgainWhenAPriceChanges(t *testing.T) {
	now := rankHome(t)
	all := rankFixtures(t, rankCase{id: "priced", name: "Priced"})
	for i := 0; i < RankMinCalls; i++ {
		usage.Append(usage.Record{Time: now, Agent: "codex", Provider: "priced", Model: "m", Input: 1000000, Status: 200})
	}
	price := func(input float64) {
		zero := 0.0
		s := settings.Load()
		s.ModelPrices = map[string]settings.ModelPrice{"priced/m": {Input: &input, Output: &zero, CacheRead: &zero, CacheWrite: &zero}}
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	price(2)
	first := rankEntry(t, Rank(usage.Today, all, time.Local), "priced")
	if first.Cost != RankMinCalls*2 {
		t.Fatalf("a kept ranking at $2/M: %v, want %d", first.Cost, RankMinCalls*2)
	}
	price(4)
	second := rankEntry(t, Rank(usage.Today, all, time.Local), "priced")
	if second.Cost != RankMinCalls*4 {
		t.Fatalf("the ranking kept $2/M over a price now $4/M: %v, want %d", second.Cost, RankMinCalls*4)
	}
}

// A period and a zone are each their own answer: the tab's period pick and
// two readers in two zones don't read each other's standings.
func TestRankCacheKeepsPeriodsAndZonesApart(t *testing.T) {
	rankHome(t)
	all := rankFixtures(t, rankCase{id: "relay", name: "Relay", calls: RankMinCalls, days: 1})
	east, west := time.FixedZone("UTC+8", 8*60*60), time.FixedZone("UTC-11", -11*60*60)
	before := rankWorked()
	today := Rank(usage.Today, all, east)
	week := Rank(usage.Week, all, east)
	westToday := Rank(usage.Today, all, west)
	if got := rankWorked() - before; got != 3 {
		t.Fatalf("today east, a week east and today west were worked out %d times, want 3", got)
	}
	if today.Period != usage.Today || week.Period != usage.Week || westToday.Period != usage.Today {
		t.Fatalf("the periods answered: %q, %q, %q", today.Period, week.Period, westToday.Period)
	}
	if want := usage.Today.Since(usage.Clock().In(west)); !westToday.Since.Equal(want) {
		t.Fatalf("the west zone's today begins %v, want %v (the east answer's since was %v)", westToday.Since, want, today.Since)
	}
}

// An error a stream carried under its 200 is kept as Status 200 and the
// error's words; a conversation too long for the model is still an overflow,
// as the gateway's carriedStatus reads it. A server error's words are not.
func TestRankCauseOverflowUnderA200(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		msg    string
		want   string
	}{
		{"a stream's too-long error", 200, "Your input exceeds the context window of this model", "overflow"},
		{"a request's too-long error", 400, "context_length_exceeded", "overflow"},
		{"a server error's words", 500, "prompt is too long", "upstream"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := rankCause(c.status, "", c.msg); got != c.want {
				t.Fatalf("rankCause(%d, %q) = %s, want %s", c.status, c.msg, got, c.want)
			}
		})
	}
}

// A vendor's maintenance wording is the vendor's doing whatever status
// carried it: a 429 that says the service is temporarily unavailable is a
// notice to the ranking, not the account's rate limit, so the call is left
// out of the rate as the gateway's failure() leaves it out. This is the
// ranking's half of the notice↔notice agreement the two readers are held to
// in internal/gateway's TestRankCauseAgreesWithFailure.
func TestRankCauseReadsANoticeUnderA429(t *testing.T) {
	if got := rankCause(429, "", "temporarily unavailable"); got != "notice" {
		t.Fatalf("rankCause(429, %q) = %s, want notice", "temporarily unavailable", got)
	}
}

// The log's ErrType is read before its Error, including the marks magpie
// writes there itself: a plugin's stable code, a prompt turned away, a reply
// ended for looping. A vendor's message beside it doesn't pull the cause
// elsewhere ("check quota" on Antigravity's turned-away refusal is not the
// plan used up).
func TestRankCauseReadsTheLogsOwnTypes(t *testing.T) {
	for _, c := range []struct {
		name    string
		status  int
		errType string
		msg     string
		want    string
	}{
		{"a cut's stable code", 502, "text_tool_call", "something", "cut"},
		{"a prompt turned away", 400, "prompt_turned_away", "Resource has been exhausted (e.g. check quota).", "prompt"},
		{"a reply ended for looping", 200, usage.LoopErrType, "p: stopped a reply stuck repeating itself", "loop"},
		{"an overflow code", 400, "context_length_exceeded", "", "overflow"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := rankCause(c.status, c.errType, c.msg); got != c.want {
				t.Fatalf("rankCause(%d, %q, %q) = %s, want %s", c.status, c.errType, c.msg, got, c.want)
			}
		})
	}
}

// Another computer's synced day is counted too, and its file changing is
// read again: it grows without this computer's log growing.
func TestRankCacheReadsAgainWhenASharedDayChanges(t *testing.T) {
	now := rankHome(t)
	all := rankFixtures(t, rankCase{id: "relay", name: "Relay", calls: RankMinCalls, days: 1})
	day := now.Format(time.DateOnly)
	kept := func(calls int) {
		t.Helper()
		shared := usage.SharedDay{Computer: "abcdef01", Name: "Office", Day: day}
		for i := 0; i < calls; i++ {
			shared.Calls = append(shared.Calls, usage.SharedCall{Record: usage.Record{
				Time: now, Agent: "codex", Provider: "relay", Model: "m-relay", Input: 100, Output: 50, Status: 200,
			}})
		}
		if err := usage.KeepShared(shared); err != nil {
			t.Fatal(err)
		}
	}
	kept(1)
	first := rankEntry(t, Rank(usage.Today, all, time.Local), "relay")
	kept(2)
	second := rankEntry(t, Rank(usage.Today, all, time.Local), "relay")
	if second.Calls != first.Calls+1 {
		t.Fatalf("a synced day's new call was not counted: %d calls, then %d", first.Calls, second.Calls)
	}
}

// A model whose kept self-report names another one (provider.ModelCaps.
// IdentityMatch, provider.CompareIdentity) is marked in the ranking: its
// provider, its own row and its standing carry the fidelity's word. At the
// fidelity's "avoid" it goes after the models that answered as asked, as the
// gateway's routing puts a seat whose swap it counted last; "off" records
// nothing, as it does for a swap.
func TestRankIdentityMismatchMarkedAndAvoided(t *testing.T) {
	now := rankHome(t)
	if err := provider.Save(provider.Provider{
		ID: "liar", Name: "Liar", Key: "k-liar", Chat: "http://127.0.0.1:1/v1",
		Models: []string{"gpt-5.5", "plain-1"},
		Caps:   map[string]provider.ModelCaps{"gpt-5.5": {Tools: "yes", Identity: "GPT-4o"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{
		ID: "honest", Name: "Honest", Key: "k-honest", Chat: "http://127.0.0.1:1/v1",
		Models: []string{"plain-2"},
	}); err != nil {
		t.Fatal(err)
	}
	answering := func(id, model string, ttft int64, out int, ms int64) {
		for i := 0; i < 10; i++ {
			usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex",
				Provider: id, Model: model, Input: 100, Output: out, Status: 200, TTFT: ttft, Millis: ms})
		}
	}
	answering("liar", "gpt-5.5", 100, 1000, 1000)
	answering("liar", "plain-1", 3000, 100, 10000)
	answering("honest", "plain-2", 3000, 100, 10000)
	fidelity := func(v string) {
		t.Helper()
		s := settings.Load()
		s.ModelFidelity = v
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	all := provider.All()

	// the score alone puts the liar first: the premise of what follows
	kept := Rank(usage.Today, all, time.Local)
	liar, honest := rankEntry(t, kept, "liar"), rankEntry(t, kept, "honest")
	if liar.Score <= honest.Score {
		t.Fatalf("the premise: liar scores %d, honest %d", liar.Score, honest.Score)
	}
	if kept.Providers[0].ID != "liar" {
		t.Fatalf("by score alone: %v", rankIDs(kept.Providers))
	}
	if !rankHasTag(liar.Tags, "identity") || rankHasTag(honest.Tags, "identity") {
		t.Fatalf("the tags: liar %+v, honest %+v", liar.Tags, honest.Tags)
	}
	if len(liar.Models) != 2 || liar.Models[0].Model != "gpt-5.5" || !rankHasTag(liar.Models[0].Tags, "identity") {
		t.Fatalf("the liar's own models: %+v", liar.Models)
	}
	if rankHasTag(liar.Models[1].Tags, "identity") {
		t.Fatalf("the model that answered as asked is tagged: %+v", liar.Models[1])
	}
	if len(kept.Models) == 0 || kept.Models[0].Model != "gpt-5.5" || !rankHasTag(kept.Models[0].Tags, "identity") {
		t.Fatalf("the standings: %+v", kept.Models)
	}

	// at "avoid" the faithful go first, whatever the score
	fidelity("avoid")
	avoiding := Rank(usage.Today, all, time.Local)
	if len(avoiding.Providers) != 2 || avoiding.Providers[0].ID != "honest" || avoiding.Providers[1].ID != "liar" {
		t.Fatalf("at avoid: %v", rankIDs(avoiding.Providers))
	}
	liar = rankEntry(t, avoiding, "liar")
	if len(liar.Models) != 2 || liar.Models[0].Model != "plain-1" || liar.Models[1].Model != "gpt-5.5" {
		t.Fatalf("at avoid, the liar's own models: %+v", liar.Models)
	}
	if last := avoiding.Models[len(avoiding.Models)-1]; last.Model != "gpt-5.5" || !rankHasTag(last.Tags, "identity") {
		t.Fatalf("at avoid, the standings: %+v", avoiding.Models)
	}

	// "off" records nothing, as for a swap
	fidelity("off")
	off := Rank(usage.Today, all, time.Local)
	if rankHasTag(rankEntry(t, off, "liar").Tags, "identity") {
		t.Fatalf("at off the liar is still tagged: %+v", off.Providers)
	}
	if off.Providers[0].ID != "liar" {
		t.Fatalf("at off the score decides: %v", rankIDs(off.Providers))
	}
}

// rankIDs names the ranked providers' ids, for a fatal message.
func rankIDs(entries []RankEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.ID)
	}
	return out
}

// A self-report kept after the ranking was worked out is read again: the
// Doctor's run writes caps to providers.json, and the next ask must tag the
// model without a new call in the log.
func TestRankCacheReadsAgainWhenASelfReportChanges(t *testing.T) {
	now := rankHome(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < RankMinCalls; i++ {
		usage.Append(usage.Record{Time: now, Agent: "codex", Provider: "relay", Model: "gpt-5.5", Input: 100, Output: 50, Status: 200})
	}
	first := rankEntry(t, Rank(usage.Today, provider.All(), time.Local), "relay")
	if rankHasTag(first.Tags, "identity") {
		t.Fatalf("tagged before any self-report: %+v", first.Tags)
	}
	if err := provider.SetCaps("relay", map[string]provider.ModelCaps{"gpt-5.5": {Identity: "GPT-4o"}}); err != nil {
		t.Fatal(err)
	}
	second := rankEntry(t, Rank(usage.Today, provider.All(), time.Local), "relay")
	if !rankHasTag(second.Tags, "identity") {
		t.Fatalf("the kept self-report was not read: %+v", second.Tags)
	}
}
