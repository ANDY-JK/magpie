package usageapi

// The ranking: how each provider's models served the requests of a period,
// told apart by what went wrong and how long things took, so a provider that
// keeps failing, keeps being refused and keeps waiting can be told from one
// that only looks that way over a few calls. Read from the same log the
// Usage page reads (the ledger's rows, split by provider and by model at
// each provider in usage.Breakdown), so the numbers agree with the page's
// own; a provider deleted since is named as it was then, and only one still
// set up can be removed from here.
//
// The five parts of a provider's score, out of 100:
//   - served (30): its requests the agent was not answered an error for,
//     full at 100%, none at a quarter of them failing. A failure the
//     gateway already handled — a plugin's cut, a vendor maintenance
//     notice — is not the model's doing, and is left out of the rate.
//   - stood (20): how often a request was answered only after a try failed
//     first, full at none, none at a tenth of them
//   - fast (20): its timed replies' speed against the period's fastest
//     provider with enough replies, full at its speed, none at a tenth of it
//   - soon (15): how long they waited for the first token, the same way
//   - fresh (15): whether it is still as good as the period says. The last
//     rankRecentDays days' error rate, when the window holds enough calls,
//     held against the period's: alike or better scores full, twice as bad
//     or worse scores none. A model that turned bad this week does not
//     ride a good month to an A.
//
// A provider with too few calls to say anything is left out of the ranking
// (Thin), but one whose every call was a try handed on to another provider
// is named even so: its refusals are what made those requests retry. One
// whose replies no session file timed keeps its score out of the two parts
// that can't be told, which are folded into the two that can. A model's
// pace is its own, held against the period's fastest model and never the
// fastest provider's, whose number is no model's to catch. Failure kinds
// are only hints, keyed by what the log kept; the page says what it reads
// them with rather than claim an account's rest or a vendor's policy.

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/failwords"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

const (
	// RankMinCalls is how many of a provider's own requests a period must
	// hold before its score is ranked: five is not a sample, and one of them
	// failing would read as a provider that serves nothing. A provider with
	// fewer is Thin unless its only rows were tries handed on, whose causes
	// are still worth naming.
	RankMinCalls = 5

	// RankMinTimed is how many timed replies a provider needs for its speed
	// and wait to say anything, and for its speed to stand as the period's
	// fastest: one fast reply says little, and a relay's single reply read
	// at 1,000 tok/s would outrank every provider that answers for a living.
	RankMinTimed = 5

	// RankFastShare is how much of the fastest provider's speed fills a
	// provider's speed points: a tenth of it gets none, its own speed or
	// more gets all.
	RankFastShare = 10

	// A provider is named for removal when it has been used on at least
	// rankDropDays different days, has served rankDropCalls requests, and
	// over rankDropShare of them failed both over the whole period and in
	// its last rankRecentDays days: used for a long time, and still bad now
	// rather than only during a bad patch weeks ago (the 11-05 ask).
	rankDropDays    = 7
	rankDropCalls   = 100
	rankDropShare   = 0.2
	rankRecentDays  = 7
	rankSteadyCalls = 20 // how many requests a "steady" tag needs
)

// RankTier is what the period holds a provider to, told on the tab so its
// numbers can be judged rather than taken on faith.
type RankTier struct {
	// Needs is how many requests a period needs of a provider for its score
	// to say anything, and Days, Calls, Errors and Still what a drop is held
	// to: days of use, requests, the share of them failing both over the
	// period and in its last Still days.
	Needs  int     `json:"needs"`
	Days   int     `json:"days"`
	Calls  int     `json:"calls"`
	Errors float64 `json:"errors"`
	Still  int     `json:"still"`
}

// RankCause is one kind of failure a provider's rows were answered with,
// and how many of them there were. A row's own failure is judged from the
// vendor's type (rate_limit_error), the words its body said, or one of
// magpie's own (a reply ended for looping, a prompt turned away). A handed-
// on try's words say what its own provider refused, though the request went
// on to another; words none of those read are "failed" alone, which is all
// the record says. These are hints from the log, not live rests.
type RankCause struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

// RankPart is one part of a provider's score: the points it got and the
// most there were. Its key names a word the page says in the reader's own
// language, so none of the page's words comes from the log.
type RankPart struct {
	Key    string  `json:"key"` // served, stood, fast, soon
	Points float64 `json:"points"`
	Most   float64 `json:"most"`
}

// RankTag is a word the ranking puts on a provider: what its period says of
// it, beside its score.
type RankTag struct {
	Key   string  `json:"key"`
	Tone  string  `json:"tone"` // good, warn, info
	Value float64 `json:"value,omitempty"`
}

// rankFidelity is what the fidelity setting and the models' kept self-reports
// say of the ranking: mark is whether a model whose answer names another
// model is tagged at all (settings.ModelFidelity isn't "off"), avoid whether
// it is ordered after the faithful (settings.ModelFidelity "avoid", as the
// gateway's routing orders its seats), and different the models each provider
// keeps such a verdict for (provider.ModelCaps.IdentityMatch,
// provider.CompareIdentity).
type rankFidelity struct {
	mark      bool
	avoid     bool
	different map[string]map[string]bool
}

// rankFidelityOf reads the setting and each provider's kept self-reports.
func rankFidelityOf(all []provider.Provider) rankFidelity {
	st := settings.Shared()
	f := rankFidelity{mark: st.ModelFidelityKept(), avoid: st.ModelFidelityAvoids()}
	for _, p := range all {
		for model, c := range p.Caps {
			if c.IdentityMatch != "different" {
				continue
			}
			if f.different == nil {
				f.different = map[string]map[string]bool{}
			}
			if f.different[p.ID] == nil {
				f.different[p.ID] = map[string]bool{}
			}
			f.different[p.ID][model] = true
		}
	}
	return f
}

// named says whether the provider keeps a verdict that the model answers as
// another model.
func (f rankFidelity) named(pid, model string) bool { return f.different[pid][model] }

// RankModel is one model's part of its provider's period: its own score,
// what it served, and what it failed with. A provider's models are ranked on
// their own, so a provider whose one model is bad can be told from one whose
// every model is. Its pace parts are the model's own, held against the
// period's fastest model and never its provider's: the fastest provider's
// models would score nothing for being as fast as it is.
type RankModel struct {
	Model string `json:"model"`
	// Name is what the user calls the model at At (provider.ModelName), ""
	// when it goes by its id: the id stays what the log keeps
	Name string `json:"name,omitempty"`
	// At is the provider the model's calls are shown under now, which can
	// be another after a merge (usage.Record.renameBy)
	At    string `json:"at"`
	Score int    `json:"score"`
	Grade string `json:"grade"`
	usage.Totals
	Causes []RankCause `json:"causes,omitempty"`
	Parts  []RankPart  `json:"parts,omitempty"`
	// Tags are what the model's kept self-report says of it: the fidelity's
	// word when the model answers as another one (rankFidelity)
	Tags []RankTag `json:"tags,omitempty"`
}

// RankedModel is one model's standing over every provider that served it in
// the period, the standings' own list beside the per-provider model rows
// each entry keeps: the same model two providers served is two modelAt
// shares (usage.ModelAtKey) and one row here, its totals their sum and its
// At the shares it was merged from, so the page can part it again.
type RankedModel struct {
	// Model is the model's id as the log keeps it, the standings' name
	// beside it (Name) what the user calls it at the provider that served
	// it most — one model at two providers can have two names, and the
	// bigger share's is the one shown
	Model string `json:"model"`
	Name  string `json:"name,omitempty"`
	// Providers are the ids that served it, the most calls first, then by
	// id: a stable order for a page that is read again while the numbers
	// move
	Providers []string `json:"providers,omitempty"`
	// At are the shares it was merged from, one a provider's, with its
	// totals and causes but no score of its own: the provider's own model
	// rows are the ones ranked
	At []RankModel `json:"at,omitempty"`
	usage.Totals
	Causes []RankCause `json:"causes,omitempty"`
	// Parts are a model's as any model row's are, the pace held against the
	// standings' own fastest model, counted from these merged totals
	Parts []RankPart `json:"parts,omitempty"`
	Score int        `json:"score"`
	Grade string     `json:"grade"`
	// Tags are what its shares' kept self-reports say of it: the fidelity's
	// word when one answered as another model (rankFidelity)
	Tags []RankTag `json:"tags,omitempty"`
}

// RankEntry is one provider's place in the ranking.
type RankEntry struct {
	Named
	Rank  int    `json:"rank"`
	Score int    `json:"score"`
	Grade string `json:"grade"` // A to E
	usage.Totals
	// Days is how many different calendar days it answered on, First and
	// Last when it first and last did: how long it has been used
	Days  int       `json:"days,omitempty"`
	First time.Time `json:"first,omitempty"`
	Last  time.Time `json:"last,omitempty"`
	// RecentCalls and RecentErrors are its last rankRecentDays days: whether
	// it is still bad now, not only over the whole period
	RecentCalls  int `json:"recentCalls,omitempty"`
	RecentErrors int `json:"recentErrors,omitempty"`
	// Causes are the kinds of its failures, the most first: what to look at
	// first when a provider reads badly
	Causes []RankCause `json:"causes,omitempty"`
	Parts  []RankPart  `json:"parts,omitempty"`
	Tags   []RankTag   `json:"tags,omitempty"`
	// Models are its models' own places, the best score first, then the
	// most calls. None when the period holds fewer than RankMinCalls of them
	Models []RankModel `json:"models,omitempty"`
	// Accounts are the subscription accounts that answered its calls, by
	// name, for a provider whose one account is the bad one
	Accounts []string `json:"accounts,omitempty"`
	// Removable is whether the page can remove it from here: a provider
	// still set up and not hidden. One with accounts is hidden from the
	// Providers page rather than deleted (provider.Delete), and a deleted
	// one is kept in the ranking but never offered again
	Removable bool `json:"removable,omitempty"`
	// Removed is when the provider was deleted, for one whose calls are
	// still in the log (Named.Deleted)
	Removed *time.Time `json:"removed,omitempty"`
	// Drop is whether it has been used for a long time and is still bad:
	// the tab names these first
	Drop bool `json:"drop,omitempty"`
}

// Ranking is what the ranking tab shows of a period.
type Ranking struct {
	Period usage.Period `json:"period"`
	Since  time.Time    `json:"since"`
	// LogVersion is the log's version the ranking was read at, 0 when the
	// log has none (a synthetic one, or one not read to its end): the page
	// asks again only when it changes (P1-8)
	LogVersion uint64 `json:"logVersion,omitempty"`
	// Tier is what the period holds a provider to
	Tier RankTier `json:"tier"`
	// Drops are the providers whose standing failure puts them in the last
	// place, named for the tab to say what to do with them
	Drops []string `json:"drops,omitempty"`
	// Providers are ranked by score, best first, and those with fewer than
	// Tier.Needs calls are left in Thin (Gone among them are the deleted),
	// except a provider whose every call was a handed-on try: its own
	// failures are still named. Drops are the ones whose standing failure
	// puts them in the last place.
	Providers []RankEntry `json:"providers"`
	// Models are the period's standings by model, over the providers: one
	// row a model whatever served it, ranked by the same order as the
	// providers, a model with fewer than RankMinCalls calls merged left out
	Models []RankedModel `json:"models,omitempty"`
	Thin   []Named       `json:"thin,omitempty"`
	Gone   []Named       `json:"gone,omitempty"`
}

// Rank is the ranking of a period, read in zone: each provider's score, what
// it failed with, and its models' own. all is the providers set up now, for
// their names and which can be removed. The answer is kept until the log, the
// prices and names its calls are read by, its period or its zone changes: the
// tab asks every few seconds, and rebuilding the period's rows each time was
// several passes over the whole log (P1-8).
func Rank(p usage.Period, all []provider.Provider, zone *time.Location) Ranking {
	if !p.Known() {
		p = usage.Month
	}
	if zone == nil {
		zone = time.Local
	}
	now := usage.Clock().In(zone)
	version, known := usage.LogVersion()
	if !known || p.IsRange() || p.Last() > 0 {
		// no version to keep an answer by (a synthetic log, or one not read
		// to its end); a picked range would pile up a key a day (#1492); a
		// rolling window's start moves with the clock although the log
		// hasn't changed (#2075)
		if !known {
			version = 0
		}
		return rankNow(p, all, zone, now, version)
	}
	meta := rankMeta(now, p.Since(now), all)
	k := rankKey{p: p, zone: zone}
	ranks.Lock()
	old, ok := ranks.entries[k]
	ranks.Unlock()
	if ok && old.version == version && old.meta == meta {
		return cloneRanking(old.value)
	}
	ranks.Lock()
	ranks.worked++
	ranks.Unlock()
	out := rankNow(p, all, zone, now, version)
	kept := cloneRanking(out)
	ranks.Lock()
	if ranks.entries == nil {
		ranks.entries = map[rankKey]rankKept{}
	}
	// a computation that began before a newer one landed keeps its place
	if previous, ok := ranks.entries[k]; !ok || previous.version <= version {
		ranks.entries[k] = rankKept{version: version, meta: meta, value: kept}
	}
	ranks.Unlock()
	return out
}

// rankKey is a ranking as asked for: a period as read in a zone has days of
// its own, so readers in two zones don't put each other's out.
type rankKey struct {
	p    usage.Period
	zone *time.Location
}

// rankKept is a ranking and what it was worked out from: the log's version
// and the prices and names around it (rankMeta).
type rankKept struct {
	version uint64
	meta    string
	value   Ranking
}

// ranks is Rank's cache, held under its own lock: a Ranking does not.
var ranks struct {
	sync.Mutex
	entries map[rankKey]rankKept
	worked  int // how many rankings were worked out, for the tests
}

// rankMeta is what a ranking depends on besides this computer's log: the
// prices and names the ledger reads its calls by (usage.PriceCacheKey), the
// other computers' days the period counts (usage.SharedVersion), and the
// providers as the tab shows them — the caller's own list, which names each
// and says which can be removed. A change to any reads differently.
func rankMeta(now, since time.Time, all []provider.Provider) string {
	h := sha256.New()
	fmt.Fprint(h, usage.PriceCacheKey(now))
	fmt.Fprint(h, usage.SharedVersion(since))
	// the fidelity setting and the kept self-reports decide the tags and the
	// order at "avoid": a change to either reads differently
	fmt.Fprintf(h, "fidelity:%q;", settings.Shared().ModelFidelity)
	for _, p := range all {
		fmt.Fprintf(h, "%q:%q:%q:%t:%t:%t;", p.ID, p.Name, p.Icon, p.Hidden, p.IsPlugin(), p.Account != nil)
		different := make([]string, 0, len(p.Caps))
		for model, c := range p.Caps {
			if c.IdentityMatch == "different" {
				different = append(different, model)
			}
		}
		slices.Sort(different)
		fmt.Fprintf(h, "identity:%q;", strings.Join(different, ","))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// rankNow works the ranking out over the log as it stands.
func rankNow(p usage.Period, all []provider.Provider, zone *time.Location, now time.Time, version uint64) Ranking {
	f := usage.Filter{Zone: zone, Through: usage.SourceGateway}
	rows := rankRows(usage.LedgerOfAt(p, f, now).Rows)
	shares := usage.Breakdown(rows, "provider")
	modelShares := usage.Breakdown(rows, "modelAt")
	fast, soon := rankPace(shares)
	mfast, msoon := rankPace(modelShares)
	tier := RankTier{Needs: RankMinCalls, Days: rankDropDays, Calls: rankDropCalls, Errors: rankDropShare, Still: rankRecentDays}
	out := Ranking{Period: p, Since: p.Since(now), LogVersion: version, Tier: tier, Providers: []RankEntry{}}
	set := map[string]provider.Provider{}
	for _, pr := range all {
		set[pr.ID] = pr
	}
	which := providerFaces(all)
	by := rankDetails(rows, now, p, zone)
	fidelity := rankFidelityOf(all)
	// different is each provider the period served a model by that answers
	// as another one: the provider's tag and, at "avoid", its place read it
	different := map[string]bool{}
	if fidelity.mark {
		for _, s := range modelShares {
			if pid, model, ok := strings.Cut(s.ID, "/"); ok && fidelity.named(pid, model) {
				different[pid] = true
			}
		}
	}
	for _, s := range shares {
		face := which(s.ID)
		d := by[s.ID]
		if s.Calls < RankMinCalls && len(d.causes) == 0 {
			out.Thin = append(out.Thin, face)
			if face.Deleted != nil {
				out.Gone = append(out.Gone, face)
			}
			continue
		}
		e := RankEntry{Named: face, Totals: s.Totals, Accounts: rankAccounts(d.accounts), Causes: rankCauses(d.causes)}
		e.Removed = face.Deleted
		if pr, ok := set[s.ID]; ok && !pr.Hidden && face.Deleted == nil {
			e.Removable = true
		}
		e.Days, e.First, e.Last = d.days, d.first, d.last
		e.RecentCalls, e.RecentErrors = d.recentCalls, d.recentErrors
		told := toldParts{
			notMyFault:   d.grace,
			recentCalls:  d.recentCalls,
			recentErrors: d.recentErrors,
			recentGrace:  d.recentGrace,
		}
		e.Parts = rankParts(s.Totals, fast, soon, told)
		for _, part := range e.Parts {
			e.Score += int(math.Round(part.Points))
		}
		e.Grade = rankGrade(e.Score)
		e.Tags = rankTags(s.Totals, e.Causes, told.notMyFault)
		if different[s.ID] {
			e.Tags = append(e.Tags, RankTag{Key: "identity", Tone: "warn"})
		}
		e.Models = rankModels(modelShares, s.ID, by, mfast, msoon, fidelity)
		e.Drop = rankDrop(e, told.notMyFault, told.recentGrace)
		out.Providers = append(out.Providers, e)
		if e.Drop {
			out.Drops = append(out.Drops, e.ID)
		}
	}
	out.Models = rankModelStandings(modelShares, by, fidelity)
	rankSort(out.Providers, different, fidelity.avoid)
	for i := range out.Providers {
		out.Providers[i].Rank = i + 1
	}
	return out
}

// rankRows are the gateway's own calls: what a provider served. A call read
// from an agent's session file names no supplier; one a client reported went
// straight to its vendor; a rejected one never went out; a probe is magpie's
// own test. A try handed on is kept for what it billed, and is a try of the
// provider that failed, not a request of its own (usage.Totals.count).
func rankRows(rows []usage.Row) []usage.Row {
	out := make([]usage.Row, 0, len(rows))
	for _, r := range rows {
		if r.Source != "" || r.IsRejected() || r.IsProbe() || r.Provider == usage.UnknownProvider {
			continue
		}
		out = append(out, r)
	}
	return out
}

// rankDetail is what a provider's rows say besides their totals: the days
// it answered on, its failures by kind, its accounts and whether its recent
// calls were as bad as its whole period.
type rankDetail struct {
	days         int
	first, last  time.Time
	seen         map[string]bool
	recentCalls  int
	recentErrors int
	grace        int // errors that were nobody's fault (notice, cut)
	recentGrace  int
	causes       map[string]int
	accounts     map[string]int
}

// rankDetails counts each provider's and each model's own detail. recent is
// the last rankRecentDays days of the period's end (now for a preset), and a
// row's day is the reader's, so a provider that was bad a month ago and has
// answered since is not "still bad".
func rankDetails(rows []usage.Row, now time.Time, p usage.Period, zone *time.Location) map[string]*rankDetail {
	end := now
	if until := p.Until(now); !until.IsZero() {
		end = until
	}
	recent := end.Add(-rankRecentDays * 24 * time.Hour)
	at := map[string]*rankDetail{}
	for _, r := range rows {
		for _, key := range []string{r.Provider, usage.ModelAtKey(r.Provider, r.Model)} {
			d := at[key]
			if d == nil {
				d = &rankDetail{causes: map[string]int{}, accounts: map[string]int{}}
				at[key] = d
			}
			d.note(r, recent, zone, key == r.Provider)
		}
	}
	for _, d := range at {
		d.days = len(d.seen)
		d.seen = nil
	}
	return at
}

// note counts one row in a provider's or a model's own detail. A try handed
// on is a failure of the provider that failed, but not a request of its own:
// its words tell a cause, its time a day of use, and neither counts as a
// call. Accounts are a provider's alone; the recent window is both kinds',
// freshness (rankParts) being a model's dimension too.
func (d *rankDetail) note(r usage.Row, recent time.Time, zone *time.Location, whole bool) {
	if d.first.IsZero() || r.Time.Before(d.first) {
		d.first = r.Time
	}
	if d.last.IsZero() || r.Time.After(d.last) {
		d.last = r.Time
	}
	if d.seen == nil {
		d.seen = map[string]bool{}
	}
	d.seen[r.Time.In(zone).Format(time.DateOnly)] = true
	if r.Failed() {
		if kind := rankCause(r.Status, r.ErrType, r.Error); kind != "" {
			d.causes[kind]++
			// a failure the gateway already handled is nobody's fault the
			// score should hold against the model (rankParts' grace) — but
			// only a try that counted as a call: a try handed on is no
			// request of its own, and usage.Totals.count leaves its failure
			// out of Calls/Errors already; subtracting it again here made a
			// 50% provider read as steady and saved it from removal
			if !r.HandedOn && (kind == "notice" || kind == "cut") {
				d.grace++
				if !r.Time.Before(recent) {
					d.recentGrace++
				}
			}
		}
	}
	if r.HandedOn {
		// its refusal made those requests retry and its words tell a cause
		// (above), but it is neither a call nor an error of the recent
		// window: the window is the period's, and the period leaves it out
		return
	}
	if !whole {
		// a model's detail: the recent window is its too
		if !r.Time.Before(recent) {
			d.recentCalls++
			if r.Failed() {
				d.recentErrors++
			}
		}
		return
	}
	if a := r.Account(); a != "" {
		d.accounts[provider.AccountShownOf(r.Provider, a)]++
	}
	if !r.Time.Before(recent) {
		d.recentCalls++
		if r.Failed() {
			d.recentErrors++
		}
	}
}

// rankPace is the fastest of the shares' speeds and the shortest of their
// waits, each of the shares with RankMinTimed timed replies: the period's
// pace each kind of group is held against. Over the providers' shares it is
// what a provider's own speed and wait are held against; over the modelAt
// shares, what a model's are (rankParts). A single fast reply does not
// stand as the period's fastest.
func rankPace(shares []usage.Share) (fast, soon float64) {
	for _, s := range shares {
		if s.Timed < RankMinTimed {
			continue
		}
		if v := s.Speed(); v > fast {
			fast = v
		}
		if w := float64(s.MeanTTFT()); w > 0 && (soon == 0 || w < soon) {
			soon = w
		}
	}
	return fast, soon
}

const (
	servedMost = 30.0
	stoodMost  = 20.0
	fastMost   = 20.0
	soonMost   = 15.0
	freshMost  = 15.0
	// RankMinFresh is how many calls the recent window needs before its
	// error rate says anything; fewer, and freshness keeps out of the way.
	RankMinFresh = 5
	// RankFreshTimes is how much worse than the period a recent error rate
	// must be before it costs the whole freshness part: twice as bad or
	// worse scores none, the same or better scores full.
	RankFreshTimes = 2
)

// rankErrRate is a group's share of calls that failed, the failures the
// gateway already handled — a plugin's cut, a vendor's maintenance notice —
// left out with the calls they failed: neither is the model's doing, and a
// provider the gateway asked again or failed over for them is not one that
// fails those calls. Served, the failing tag and the removal advice
// all read it, so none of them marks down what the others spare.
func rankErrRate(calls, errors, grace int) float64 {
	return float64(errors-grace) / float64(max(1, calls-grace))
}

// rankParts scores a period out of 100: served, stood, fast and soon as
// before, at their new weights, and fresh — whether the last
// rankRecentDays days still serve as well as the period says. told carries
// what the log read beyond the totals: the failures that were nobody's
// fault (a plugin's cut, a vendor's notice), and the recent window's own
// calls and errors. Both may be zero-valued by a caller without them; the
// score then reads as it did, at the new weights.
func rankParts(t usage.Totals, fast, soon float64, told toldParts) []RankPart {
	// a failure the gateway already retried or failed over — the plugin's
	// cut, the vendor's maintenance notice — is not this model's quality.
	// It leaves the rate, with the call: the model served the agent nothing
	// either time, but marking it down twice (served and stood) for what
	// the vendor said "come back later" would tell the user to drop a
	// model that is fine.
	errRate := rankErrRate(t.Calls, t.Errors, told.notMyFault)
	served := clamp01(1 - errRate/0.25)
	tried := float64(t.Retried) / float64(max(1, t.Calls))
	stood := clamp01(1 - tried/0.1)
	parts := []RankPart{
		{Key: "served", Points: math.Round(served * servedMost), Most: servedMost},
		{Key: "stood", Points: math.Round(stood * stoodMost), Most: stoodMost},
	}
	fresh := RankPart{Key: "fresh", Points: freshMost, Most: freshMost}
	if told.recentCalls >= RankMinFresh {
		period := errRate
		recent := rankErrRate(told.recentCalls, told.recentErrors, told.recentGrace)
		switch {
		case period <= 0 && recent > 0, recent > period*RankFreshTimes:
			fresh.Points = 0
		case recent <= period:
			// as good as the period, or better: full
		default:
			// between: linear from full at the period's rate to none at
			// twice it
			fresh.Points = math.Round(clamp01(1-(recent/period-1)/(RankFreshTimes-1)) * freshMost)
		}
	} else {
		// too few recent calls to say: the part folds into served, the one
		// it most resembles, so a quiet model is not marked down for being
		// quiet. It is not listed apart — the parts then still sum to 100.
		servedMostNow := servedMost + freshMost
		parts[0].Most, parts[0].Points = servedMostNow, math.Round(served*servedMostNow)
		fresh = RankPart{Key: "fresh"} // folded, not shown
	}
	if t.Timed < RankMinTimed {
		// nothing timed: fast and soon fold into the two that could be
		// told (#3464's lesson: a vendor that counts no cache is not one
		// that misses it), freshness beside them if it said nothing too
		usable := servedMost + stoodMost
		if fresh.Most > fresh.Points {
			usable += fresh.Most - fresh.Points
		}
		servedShare, stoodShare := servedMost/usable, stoodMost/usable
		parts[0].Most, parts[0].Points = usable, math.Round(served*usable*servedShare)
		parts[1].Most, parts[1].Points = usable, math.Round(stood*usable*stoodShare)
		return parts
	}
	fastPart := 0.0
	if fast > 0 {
		switch speed := t.Speed(); {
		case speed >= fast:
			fastPart = 1
		case speed >= fast/RankFastShare:
			fastPart = clamp01(speed / fast)
		}
	}
	wait := 0.0
	if soon > 0 {
		switch w := float64(t.MeanTTFT()); {
		case w <= soon:
			wait = 1
		case w <= soon*3:
			wait = clamp01(soon / w * 3)
		}
	}
	return append(parts,
		RankPart{Key: "fast", Points: math.Round(fastPart * fastMost), Most: fastMost},
		RankPart{Key: "soon", Points: math.Round(wait * soonMost), Most: soonMost},
		fresh)
}

// rankGrade is a provider's score as a letter, for a narrow column: A for
// 85 and over, B for 70, C for 55, D for 40, E below.
func rankGrade(score int) string {
	switch {
	case score >= 85:
		return "A"
	case score >= 70:
		return "B"
	case score >= 55:
		return "C"
	case score >= 40:
		return "D"
	}
	return "E"
}

// toldParts is what the log read beyond a group's totals, for the score's
// fairness and freshness: the failures the gateway already handled (not the
// model's quality), and the recent window's own calls and errors.
type toldParts struct {
	// notMyFault is how many of the period's errors were a plugin's cut or
	// a vendor's notice: the gateway asked again or failed over, and the
	// model is not marked down for them.
	notMyFault int
	// recentCalls and recentErrors are the last rankRecentDays days of the
	// period, and recentGrace the not-my-fault ones among the errors.
	recentCalls  int
	recentErrors int
	recentGrace  int
}

// rankTags says what a provider's period is worth a word beside its score.
// notMyFault is the failures the gateway already handled (a cut, a notice):
// they leave the rate with the calls they failed, as served leaves them, so
// a provider the vendor asked to come back later for is not tagged failing.
func rankTags(t usage.Totals, causes []RankCause, notMyFault int) []RankTag {
	var tags []RankTag
	errRate := rankErrRate(t.Calls, t.Errors, notMyFault)
	if t.Calls >= rankSteadyCalls {
		switch {
		case errRate <= 0.01:
			tags = append(tags, RankTag{Key: "steady", Tone: "good", Value: errRate})
		case errRate >= rankDropShare:
			tags = append(tags, RankTag{Key: "failing", Tone: "warn", Value: errRate})
		}
	}
	if t.Timed >= RankMinTimed {
		switch v := t.Speed(); {
		case v >= 100:
			tags = append(tags, RankTag{Key: "fast", Tone: "good", Value: v})
		case v > 0 && v < 20:
			tags = append(tags, RankTag{Key: "slow", Tone: "warn", Value: v})
		}
		if w := t.MeanTTFT(); w >= 10000 {
			tags = append(tags, RankTag{Key: "slow-start", Tone: "warn", Value: float64(w)})
		}
	}
	if len(causes) > 0 && causes[0].Key != "failed" {
		tags = append(tags, RankTag{Key: causes[0].Key, Tone: "warn", Value: float64(causes[0].Count)})
	}
	if t.Unpriced > 0 && t.Unpriced == t.Calls {
		tags = append(tags, RankTag{Key: "unpriced", Tone: "info"})
	}
	return tags
}

// rankDrop is whether a provider has been used for a long time and is still
// bad: enough days and requests, and over rankDropShare of them failing both
// over the whole period and in its last rankRecentDays days. The failures
// the gateway already handled (rankErrRate's grace) are not counted, as the
// failing tag does not count them: a vendor's notice or a plugin's
// cut is no reason to advise removing a provider. A provider that was bad a
// month ago and has answered since is not named.
func rankDrop(e RankEntry, notMyFault, recentGrace int) bool {
	if e.Days < rankDropDays || e.Calls < rankDropCalls || e.RecentCalls < rankDropCalls/10 {
		return false
	}
	return rankErrRate(e.Calls, e.Errors, notMyFault) >= rankDropShare &&
		rankErrRate(e.RecentCalls, e.RecentErrors, recentGrace) >= rankDropShare
}

// rankModels ranks one provider's models, the best score first and then the
// most calls. A model with fewer than RankMinCalls is left out: one call
// says nothing, and a provider with one call per model would be a list of
// ones. Its pace is the model's own: mfast and msoon are rankPace over the
// modelAt shares, the period's fastest model share's speed and shortest
// wait, so a model is held against the models and not its provider. A model
// whose kept self-report names another one is tagged, and at the fidelity's
// "avoid" goes after the models that answered as asked.
func rankModels(shares []usage.Share, id string, by map[string]*rankDetail, mfast, msoon float64, fidelity rankFidelity) []RankModel {
	out := []RankModel{}
	prefix := id + "/"
	for _, s := range shares {
		model, ok := strings.CutPrefix(s.ID, prefix)
		if !ok || s.Calls < RankMinCalls {
			continue
		}
		m := RankModel{Model: model, At: id, Totals: s.Totals}
		if n, ok := provider.ModelName(id, model); ok {
			m.Name = n
		}
		if fidelity.mark && fidelity.named(id, model) {
			m.Tags = append(m.Tags, RankTag{Key: "identity", Tone: "warn"})
		}
		if d := by[s.ID]; d != nil {
			m.Causes = rankCauses(d.causes)
			m.Parts = rankParts(s.Totals, mfast, msoon, toldParts{
				notMyFault:   d.grace,
				recentCalls:  d.recentCalls,
				recentErrors: d.recentErrors,
				recentGrace:  d.recentGrace,
			})
		} else {
			m.Parts = rankParts(s.Totals, mfast, msoon, toldParts{})
		}
		for _, part := range m.Parts {
			m.Score += int(math.Round(part.Points))
		}
		m.Grade = rankGrade(m.Score)
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ct := rankFidelityOrder(fidelity.named(id, out[i].Model), fidelity.named(id, out[j].Model), fidelity.avoid); ct != 0 {
			return ct < 0
		}
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Calls > out[j].Calls
	})
	return out
}

// rankModelStandings is one row per model over the providers that served it:
// the standings' list beside the per-provider model rows each entry keeps. A
// share (modelAt, "provider/model") is summed under its model alone, the
// provider id being everything before the first "/" — a provider's id holds
// none and a model's may hold more — and a model the log names nothing for
// has no standing. The gate is RankMinCalls on the merged calls, so a model
// each provider served too little of to rank still stands once they are
// summed. Its pace is a model's own, held against the standings' fastest
// model: the fastest speed and shortest wait of the period among the merged
// totals with RankMinTimed timed replies, counted here from the merges
// rather than rankPace over the shares, because a standing's pace is its
// merged pace — shares too few to time each alone still time merged, and a
// model of two providers is held against what the models' totals say, not
// what one share of another model did.
func rankModelStandings(shares []usage.Share, by map[string]*rankDetail, fidelity rankFidelity) []RankedModel {
	type merged struct {
		shares    []usage.Share
		totals    usage.Totals
		at        []RankModel
		calls     map[string]int
		causes    map[string]int
		told      toldParts
		different bool // a share's kept self-report named another model
	}
	at := map[string]*merged{}
	var order []string
	for _, s := range shares {
		pid, model, ok := strings.Cut(s.ID, "/")
		if !ok || pid == "" || model == "" {
			continue
		}
		m := at[model]
		if m == nil {
			m = &merged{calls: map[string]int{}, causes: map[string]int{}}
			at[model], order = m, append(order, model)
		}
		m.shares = append(m.shares, s)
		m.calls[pid] += s.Calls
		share := RankModel{Model: model, At: pid, Totals: s.Totals}
		if n, ok := provider.ModelName(pid, model); ok {
			share.Name = n
		}
		if fidelity.mark && fidelity.named(pid, model) {
			share.Tags = append(share.Tags, RankTag{Key: "identity", Tone: "warn"})
			m.different = true
		}
		m.at = append(m.at, share)
		if d := by[s.ID]; d != nil {
			for k, n := range d.causes {
				m.causes[k] += n
			}
			m.told.notMyFault += d.grace
			m.told.recentCalls += d.recentCalls
			m.told.recentErrors += d.recentErrors
			m.told.recentGrace += d.recentGrace
		}
	}
	// the standings' own pace, as rankPace is the providers': the fastest
	// model's speed and the shortest wait of the period, each of the models
	// whose merged replies RankMinTimed of them timed — what a standing's
	// speed and wait are held against, so the fastest model scores its pace
	// in full whether its shares were fast together or one alone
	var mfast, msoon float64
	for _, m := range at {
		m.totals = usage.MergedTotals(m.shares)
		if m.totals.Timed < RankMinTimed {
			continue
		}
		if v := m.totals.Speed(); v > mfast {
			mfast = v
		}
		if w := float64(m.totals.MeanTTFT()); w > 0 && (msoon == 0 || w < msoon) {
			msoon = w
		}
	}
	out := make([]RankedModel, 0, len(order))
	for _, model := range order {
		m := at[model]
		t := m.totals
		if t.Calls < RankMinCalls {
			continue
		}
		e := RankedModel{Model: model, At: m.at, Totals: t}
		e.Providers = rankModelProviders(m.calls)
		if n, ok := provider.ModelName(e.Providers[0], model); ok {
			e.Name = n
		}
		e.Causes = rankCauses(m.causes)
		if m.different {
			e.Tags = append(e.Tags, RankTag{Key: "identity", Tone: "warn"})
		}
		e.Parts = rankParts(t, mfast, msoon, m.told)
		for _, part := range e.Parts {
			e.Score += int(math.Round(part.Points))
		}
		e.Grade = rankGrade(e.Score)
		out = append(out, e)
	}
	slices.SortStableFunc(out, func(a, b RankedModel) int {
		if ct := rankFidelityOrder(at[a.Model].different, at[b.Model].different, fidelity.avoid); ct != 0 {
			return ct
		}
		return rankOrder(a.Score, a.Calls, a.Model, b.Score, b.Calls, b.Model)
	})
	return out
}

// rankModelProviders is the ids that served a standing's model, the most
// calls first, then by id: the first is the one the model is named by.
func rankModelProviders(calls map[string]int) []string {
	out := make([]string, 0, len(calls))
	for id := range calls {
		out = append(out, id)
	}
	slices.SortStableFunc(out, func(a, b string) int {
		if calls[a] != calls[b] {
			return calls[b] - calls[a]
		}
		return strings.Compare(a, b)
	})
	return out
}

// rankAccounts names the subscription accounts that answered a provider's
// calls, the most calls first: a provider whose one account is the bad one
// is told by it. None when no record names an account.
func rankAccounts(at map[string]int) []string {
	if len(at) == 0 {
		return nil
	}
	out := make([]string, 0, len(at))
	for a := range at {
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if at[out[i]] != at[out[j]] {
			return at[out[i]] > at[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}

// rankOrder is the ranking's order — the best score first, then the most
// calls, then by name: a stable order for a page that is read again while
// the numbers move. rankSort and the model standings' sort share it.
func rankOrder(aScore, aCalls int, aName string, bScore, bCalls int, bName string) int {
	if aScore != bScore {
		return bScore - aScore
	}
	if aCalls != bCalls {
		return bCalls - aCalls
	}
	return strings.Compare(aName, bName)
}

// rankFidelityOrder is the fidelity's place before rankOrder: at "avoid", a
// model that names another one goes after the faithful whatever its score,
// as the gateway's routing takes such a seat after the faithful; otherwise
// it says nothing.
func rankFidelityOrder(aDifferent, bDifferent, avoid bool) int {
	if !avoid || aDifferent == bDifferent {
		return 0
	}
	if aDifferent {
		return 1
	}
	return -1
}

// rankSort puts the providers in rankOrder's order, the fidelity's "avoid"
// before it: a provider that served a model answering as another one goes
// after the faithful.
func rankSort(entries []RankEntry, different map[string]bool, avoid bool) {
	slices.SortStableFunc(entries, func(a, b RankEntry) int {
		if ct := rankFidelityOrder(different[a.ID], different[b.ID], avoid); ct != 0 {
			return ct
		}
		return rankOrder(a.Score, a.Calls, a.Name, b.Score, b.Calls, b.Name)
	})
}

// rankCauseWords are the words a failure's record is read by: a vendor's own
// type (the log's ErrType) first, then the words its body said (the log's
// Error), then magpie's own. Only what the log keeps, so a ranking read years
// later says what it said when it was read. A nil Words is a kind whose words
// are shared with the gateway in internal/failwords — a conversation too long
// for the model, a plugin's cut, a vendor's maintenance notice — read by
// rankSharedCause where the table gives it, so the ranking keeps its order.
var rankCauseWords = []struct {
	Key   string
	Words []string
}{
	// a vendor's own type, which the log keeps as ErrType (a numeric error
	// code names that code, not a quota word hidden in a vendor's message)
	{"rate_limit", []string{"rate_limit_error", "rate_limit_exceeded", "too_many_requests", "resource_exhausted", "throttled", "slow_down"}},
	{"quota", []string{"usage_limit_reached", "insufficient_quota", "quota_exceeded", "limit_reached"}},
	{"credit", []string{"insufficient_balance", "insufficient_credit", "billing_hard_limit_exceeded", "account_deactivated"}},
	{"auth", []string{"authentication_error", "invalid_api_key", "unauthorized", "permission_denied", "expired_token"}},
	{"overflow", []string{"context_length_exceeded", "request_too_large", "too_many_tokens"}},
	{"loop", []string{usage.LoopErrType}},
	// a vendor's words, which the log keeps as Error
	{"quota", []string{"quota", "usage limit", "usage_limit", "out of budget", "limit reached", "额度", "用量", "套餐", "上限"}},
	{"credit", []string{"insufficient balance", "insufficient credit", "credits exhausted", "余额", "欠费", "请充值"}},
	{"rate_limit", []string{"rate limit", "frequency limit", "too many requests", "per minute", "per second", "rpm", "tpm", "频率", "太频繁", "速率"}},
	{"auth", []string{"invalid api key", "api key not valid", "unauthorized", "authentication", "access token", "登录", "鉴权"}},
	{"restricted", []string{provider.WBRestrictedHint, provider.ZCodeRestrictedHint, "已被限制", "存在异常行为"}},
	{"verify", []string{"validation_required", "verify your account", "验证"}},
	{"refused", []string{"content policy", "safety system", "blocked by", "违规"}},
	{"overflow", nil},
	{"prompt", []string{"prompt_turned_away", "unapproved channel", "system prompt"}},
	{"loop", []string{"stuck in a loop"}},
	{"cut", nil},
	{"notice", nil},
}

// rankCause says what kind of failure a record is, "" when it is none. The
// record keeps a vendor's own error type (or numeric code, which is not a
// word to match) and the words its body said; a word of ErrType wins over a
// word of the body, so "rate_limit_error: your quota is fine" is a rate
// limit and not a spent quota. The words of a too-long request, a plugin's
// cut and a vendor's maintenance notice are failwords', the same ones the
// gateway's failure() reads, so the two pages agree on what is nobody's
// fault (arch-1).
func rankCause(status int, errType, msg string) string {
	if status < 400 && msg == "" && errType == "" {
		return ""
	}
	t := strings.ToLower(strings.TrimSpace(errType))
	m := strings.ToLower(msg)
	if t != "" && !rankNumeric(t) {
		for _, c := range rankCauseWords {
			if c.Words == nil {
				if rankSharedCause(c.Key, status, t) {
					return c.Key
				}
				continue
			}
			if rankWordIn(t, c.Words) {
				return c.Key
			}
		}
	}
	for _, c := range rankCauseWords {
		if c.Words == nil {
			if rankSharedCause(c.Key, status, msg) {
				return c.Key
			}
			continue
		}
		if rankWordIn(m, c.Words) {
			return c.Key
		}
	}
	if status == 403 && (strings.Contains(m, "restricted") || strings.Contains(m, "限制")) {
		return "restricted"
	}
	if status >= 500 {
		return "upstream"
	}
	return "failed"
}

// rankSharedCause reads the kinds whose words the gateway shares
// (internal/failwords), in rankCauseWords' order. A too-long request says so
// whatever status carried its words: an error a stream carried under its 200
// is kept in the log as Status 200 with the error's words in Error, and
// stands for the request error it was, as the gateway's carriedStatus reads
// it before failure() classifies it. A 5xx is not an overflow by these words
// alone.
func rankSharedCause(key string, status int, msg string) bool {
	switch key {
	case "overflow":
		if status < 400 {
			status = 400
		}
		return failwords.Overflow(status, msg)
	case "cut":
		return failwords.Cut(msg)
	case "notice":
		return failwords.Notice(msg)
	}
	return false
}

// rankNumeric is whether s is a number, as a vendor's error code is.
func rankNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// rankWordIn is whether any of words is in s.
func rankWordIn(s string, words []string) bool {
	for _, w := range words {
		if w != "" && strings.Contains(s, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

// rankCauses tells a group's failures apart, the most first.
func rankCauses(counts map[string]int) []RankCause {
	if len(counts) == 0 {
		return nil
	}
	out := []RankCause{}
	for k, n := range counts {
		if n > 0 {
			out = append(out, RankCause{Key: k, Count: n})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// clamp01 is v held between 0 and 1.
func clamp01(v float64) float64 {
	return math.Max(0, math.Min(1, v))
}

// cloneRanking is r with lists of its own: an answer kept by the cache is
// handed out without its caller and the next reader sharing what one of
// them writes.
func cloneRanking(r Ranking) Ranking {
	r.Drops = slices.Clone(r.Drops)
	r.Providers = slices.Clone(r.Providers)
	for i := range r.Providers {
		e := &r.Providers[i]
		e.Causes = slices.Clone(e.Causes)
		e.Parts = slices.Clone(e.Parts)
		e.Tags = slices.Clone(e.Tags)
		e.Accounts = slices.Clone(e.Accounts)
		e.Models = cloneRankModels(e.Models)
	}
	r.Models = slices.Clone(r.Models)
	for i := range r.Models {
		m := &r.Models[i]
		m.Providers = slices.Clone(m.Providers)
		m.Causes = slices.Clone(m.Causes)
		m.Parts = slices.Clone(m.Parts)
		m.Tags = slices.Clone(m.Tags)
		m.At = cloneRankModels(m.At)
	}
	r.Thin = cloneNamed(r.Thin)
	r.Gone = cloneNamed(r.Gone)
	return r
}

// cloneRankModels is ms with each model's causes, parts and tags of its own.
func cloneRankModels(ms []RankModel) []RankModel {
	out := slices.Clone(ms)
	for i := range out {
		out[i].Causes = slices.Clone(out[i].Causes)
		out[i].Parts = slices.Clone(out[i].Parts)
		out[i].Tags = slices.Clone(out[i].Tags)
	}
	return out
}

// cloneNamed is ns with each named provider's deleted time and merged ids of
// its own.
func cloneNamed(ns []Named) []Named {
	out := slices.Clone(ns)
	for i := range out {
		out[i].Merged = slices.Clone(out[i].Merged)
		if out[i].Deleted != nil {
			at := *out[i].Deleted
			out[i].Deleted = &at
		}
	}
	return out
}
