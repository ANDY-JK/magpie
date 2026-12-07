package gateway

// The capability letters a pool routed by score found missing, asked for in
// the background: a candidate its provider has no letters for
// (Provider.Caps), or letters older than the probes re-ask for, is offered
// by the plan (weighRouted), and this asks it — the same requests a Test
// capabilities run sends, with the rules it keeps (only an endpoint a test
// reaches directly, translated and sign-in ones skipped, a tiny request,
// its timeout) — and keeps what settles with provider.SetCaps, where the
// pickers' rows and the plan's ability dimension read it.
//
// Nothing here waits on a request: offering takes only a place in the
// queue, the asking runs in this loop, and a probe that fails touches
// neither a route nor a health score (the provider's test path notes
// neither). The guardrails are the probe's own: a model at most once a
// day, and seven days once its letters settled; two asked at once; six
// starting in ten minutes; two hundred in a day — past it the queue waits
// for tomorrow, said once in the log; a failure asked again at an hour,
// then six, then a day. settings.AutoCapProbe turns it all off.
//
// Only the magpie serving the gateway runs the loop (WhileServing), and
// only a loop that runs takes offers — a test's Server never reaches a
// vendor for this.

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

const (
	// capProbeStale is the age at which letters from before the ladder are
	// asked again: seven days. A record written then has no interval of its
	// own and reads as this — not as zero, which would ask every settled
	// model at once on the first start after the upgrade.
	capProbeStale = 7 * 24 * time.Hour
	// capProbeAtOnce is how many probes may be under way at the same time.
	capProbeAtOnce = 2
	// capProbeTenMin is how many may start within ten minutes of one
	// another.
	capProbeTenMin = 6
	// capProbeADay is how many may start in a day; past it the queue waits
	// for the next one.
	capProbeADay = 200
	// capProbeQueueMost is the most offered at once: past it an offer is
	// dropped, and the next plan that lacks the model offers it again.
	capProbeQueueMost = 1024
	// capProbeWait is how long one model's letters are waited for: the
	// test and its three capability probes, each within testWait.
	capProbeWait = 2 * time.Minute
)

// capProbeLadder is how long a model that keeps its letters is left alone
// before it is asked again: a day, then three, then a week, then a
// fortnight. A relay that answers the same way each time is asked less and
// less; one that fails drops to the bottom of the ladder.
var capProbeLadder = []time.Duration{
	24 * time.Hour,
	3 * 24 * time.Hour,
	7 * 24 * time.Hour,
	15 * 24 * time.Hour,
}

// capProbeEvery is how long after r's last success the model is asked
// again: its own interval up the ladder, the oldest rung at the top, and
// capProbeStale for a record from before the ladder had one (its interval
// reads zero, and zero would mean "now").
func capProbeEvery(r capProbeRecord) time.Duration {
	if r.Interval <= 0 {
		return capProbeStale
	}
	return r.Interval
}

// capProbeRung is how long a model with streak successes in a row is left
// alone: the ladder's rung, the last one at the top.
func capProbeRung(streak int) time.Duration {
	if streak < 1 {
		return capProbeLadder[0]
	}
	return capProbeLadder[min(streak, len(capProbeLadder))-1]
}

// capProbeBackoff is how long after the n-th failed attempt (the first an
// hour, then six of them, then a day) the next may go.
func capProbeBackoff(fails int) time.Duration {
	switch {
	case fails <= 1:
		return time.Hour
	case fails == 2:
		return 6 * time.Hour
	}
	return 24 * time.Hour
}

// capProbeKey is the model a probe asks: its provider and its id there.
type capProbeKey struct{ id, model string }

// capProbeRecord is what one model's last probe made, kept in caps.json
// beside providers.json so the ladder and the backoff survive a restart:
// when it was asked, what came of it, how long it is left alone, and — a
// failure — how many it has failed in a row and when the next may go.
type capProbeRecord struct {
	At       time.Time     `json:"at,omitzero"`
	OK       bool          `json:"ok"`
	Said     string        `json:"said,omitempty"`
	Fails    int           `json:"fails,omitempty"`
	Next     time.Time     `json:"next,omitzero"`
	Streak   int           `json:"streak,omitempty"`
	Interval time.Duration `json:"interval,omitzero"`
	// Identity is what the model said it is, asked the same run as the
	// capability letters (a self-report, kept beside them)
	Identity string `json:"identity,omitempty"`
	// Washed says the words this record holds were washed against the
	// provider's own key before they were kept. A record from before that
	// was done says nothing, and its words are dropped unless the provider
	// is here to wash them against (loadCapProbes).
	Washed bool `json:"washed,omitempty"`
}

// savedCapProbes is caps.json's shape: the records, and the day's probe
// count, so a restart doesn't hand the day a fresh budget.
type savedCapProbes struct {
	Records map[string]capProbeRecord `json:"records,omitempty"`
	Day     string                    `json:"day,omitempty"`
	DayN    int                       `json:"dayN,omitempty"`
}

// capProbes is the offers waiting, what the probes made of the models
// asked, and the budget's counts. The queue holds the offered models in
// the order they were offered; a turn takes the first one whose gates are
// open. looping says a probe loop is up: it is the only taker of offers.
var capProbes = struct {
	sync.Mutex
	queued  map[capProbeKey]bool // offered, waiting or being asked
	wait    []capProbeKey
	recs    map[capProbeKey]capProbeRecord
	asking  int         // probes under way
	tenMin  []time.Time // when each of the window's probes started
	day     string
	dayN    int
	daySaid bool // the day's budget said spent once
	dirty   bool // what this process made and hasn't written
	looping atomic.Bool
}{queued: map[capProbeKey]bool{}, recs: map[capProbeKey]capProbeRecord{}}

// capProbePath is the file the records are kept in.
func capProbePath() string { return filepath.Join(filepath.Dir(provider.Path()), "caps.json") }

// capProbesLoaded: the paths whose file this process read already, read
// once each (scoresLoaded's way).
var capProbesLoaded = struct {
	sync.Mutex
	from map[string]bool
}{from: map[string]bool{}}

// loadCapProbes reads what the probes of a magpie before this one made,
// once for each file, at New. A file that can't be read or parsed adds
// nothing: the probes begin again, and the next attempt writes it anew.
func loadCapProbes() {
	path := capProbePath()
	capProbesLoaded.Lock()
	defer capProbesLoaded.Unlock()
	if capProbesLoaded.from[path] {
		return
	}
	capProbesLoaded.from[path] = true
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) { // a first run has no file: nothing said
			log.Printf("caps.json: unreadable, the capability probes begin again: %v", err)
		}
		return
	}
	var saved savedCapProbes
	if err := json.Unmarshal(b, &saved); err != nil {
		log.Printf("caps.json: unparsable, the capability probes begin again: %v", err)
		return
	}
	// a relay's own key has no shape a rule knows, so the saved providers'
	// keys are made known before the old text is washed: one a vendor
	// echoed in a self-report before the probe scrubbed it is still caught
	// keyed are the providers whose own key is here, so a record of theirs
	// can be washed against it; a record of another one (a provider the
	// user deleted, or one whose key is kept elsewhere) can't be vouched
	// for. known says the providers were read at all: a file that can't be
	// read says nothing, and nothing is dropped then.
	keyed := map[string]bool{}
	known := false
	if ps, err := provider.Stored(); err == nil {
		known = true
		for _, p := range ps {
			provider.RememberKeys(p)
			if p.Key != "" || len(p.Keys) > 0 {
				keyed[p.ID] = true
			}
		}
	}
	capProbes.Lock()
	washed := false
	for key, r := range saved.Records {
		id, model, ok := strings.Cut(key, "\x00")
		if !ok || id == "" || model == "" {
			continue
		}
		if k := (capProbeKey{id, model}); !capProbes.queued[k] {
			if _, had := capProbes.recs[k]; !had {
				// a file from before the probe's answer was scrubbed may
				// hold a key the vendor echoed in the model's self-report
				// or in the words the probe was kept with: both are washed
				// before they are kept or shown, and written back so they
				// don't stay on the disk for good
				wasID, wasSaid := r.Identity, r.Said
				r.Identity = redact.Scrub(r.Identity)
				r.Said = redact.Scrub(r.Said)
				washed = washed || r.Identity != wasID || r.Said != wasSaid
				if !r.Washed {
					// what this record holds was never washed against the
					// provider's own key: where the provider is here to wash
					// it, the words above are what is left of it; where it
					// isn't (the user deleted the provider, or its key is
					// kept elsewhere), what it said can't be vouched for
					// and goes, the record's timing staying
					if known && !keyed[id] {
						r.Identity, r.Said = "", ""
					}
					r.Washed = true
					washed = true
				}
				capProbes.recs[k] = r
			}
		}
	}
	capProbes.day, capProbes.dayN = saved.Day, saved.DayN
	if washed {
		capProbes.dirty = true
	}
	capProbes.Unlock()
	if washed {
		saveCapProbes()
	}
}

// capProbeSaveMu holds a save from its snapshot to its rename, the two
// saves a pair of probes finishing together would race with: their
// snapshots and renames stay in order, the later one carrying what
// arrived during the earlier one's write, and one temp file is never
// written through two hands at once.
var capProbeSaveMu sync.Mutex

// capProbeSaveHold holds a save mid-flight, after its snapshot: swapped
// in tests, nil as the gateway runs.
var capProbeSaveHold func()

// saveCapProbes writes the records and the day's count, what this process
// made and hasn't written yet. Called on the probe loop's goroutine and on
// each finishing probe's, never on a request's path. dirty is cleared when
// the snapshot is taken; a record that arrives during the write set dirty
// again, and its own save — the next one saveMu lets in, or the loop's
// last — writes it.
func saveCapProbes() {
	capProbeSaveMu.Lock()
	defer capProbeSaveMu.Unlock()
	capProbes.Lock()
	if !capProbes.dirty {
		capProbes.Unlock()
		return
	}
	out := savedCapProbes{Records: map[string]capProbeRecord{}, Day: capProbes.day, DayN: capProbes.dayN}
	for k, r := range capProbes.recs {
		out.Records[k.id+"\x00"+k.model] = r
	}
	capProbes.dirty = false
	capProbes.Unlock()
	if capProbeSaveHold != nil {
		capProbeSaveHold()
	}
	b, err := json.Marshal(out)
	if err != nil {
		return
	}
	path := capProbePath()
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	target, err := edit.Target(path) // a symlink stays, its target written
	if err != nil {
		return
	}
	// a temp file of the save's own, flushed before it is renamed over
	// target (steady WriteFile): what reaches target is whole, whichever
	// of two racing saves renames last
	if steady.WriteFile(target, b, 0o600) != nil {
		return
	}
}

// capProbeRecordOf is the last probe's record for model of id, and whether
// there is one.
func capProbeRecordOf(id, model string) (capProbeRecord, bool) {
	capProbes.Lock()
	defer capProbes.Unlock()
	r, ok := capProbes.recs[capProbeKey{id, model}]
	return r, ok
}

// capProbeDueNow says the model may be asked now, given what its last
// probe made: none yet, letters gone stale, or a failure past its backoff
// and not this day's.
func capProbeDueNow(r capProbeRecord, has bool, now time.Time) bool {
	if !has {
		return true
	}
	if r.OK {
		return now.Sub(r.At) >= capProbeEvery(r)
	}
	return !now.Before(r.Next) && !capProbeSameDay(r.At, now)
}

// capProbeSameDay says at falls on the day now does: a model is asked at
// most once a day.
func capProbeSameDay(at, now time.Time) bool {
	return at.Format("2006-01-02") == now.Format("2006-01-02")
}

// needsProbing says a pool routed by score saw model of p without the
// letters it would weigh: none these probes settled yet, or settled longer
// ago than their own interval on the ladder (capProbeEvery). The candidate
// is held out or scored half for it — the probe asks what the plan missed.
func needsProbing(p provider.Provider, model string, now time.Time) bool {
	r, ok := capProbeRecordOf(p.ID, model)
	return capProbeDueNow(r, ok, now)
}

// capProbeWanted says a score route may offer model to the background
// probe. A model the user left unselected is never asked about: a route
// weighing everything the vendor lists must not spend requests on one
// magpie does not serve.
func capProbeWanted(p provider.Provider, model string, now time.Time) bool {
	return p.Chosen(model) && needsProbing(p, model, now)
}

// relayProbes is whether p is a relay this computer added itself — a
// custom provider, no preset's, no signed-in account's, no plugin's — and
// has a key and models to ask. Those are the ones swept daily: a
// subscription's or a preset's models are asked where score routing needs
// them, not on a timer, so no vendor's terms or plan is probed unasked.
func relayProbes(p provider.Provider) bool {
	if p.Preset != "" || p.Account != nil || p.IsPlugin() || p.Off {
		return false
	}
	return (p.Key != "" || len(p.Keys) > 0) && len(p.Models) > 0
}

// sweepRelayProbes offers every model of every relay whose letters are due,
// once a day: the day's first turn of the probe loop. A model asked today
// is not offered again (capProbeDueNow), so the sweep costs one walk of
// the providers a day.
func sweepRelayProbes(now time.Time) {
	if !capProbes.looping.Load() || !settings.Shared().AutoCapProbeOn() {
		return
	}
	var relays, due, offered int
	for _, p := range provider.All() {
		if !relayProbes(p) {
			continue
		}
		relays++
		for _, m := range p.Models {
			if !needsProbing(p, m, now) {
				continue
			}
			due++
			if capProbeOffer(p.ID, m) {
				offered++
			}
		}
	}
	// once a day, whatever came of it: the one line that says the sweep ran
	log.Printf("cap probe: the day's sweep of this computer's relays: %d relay(s), %d model(s) due, %d offered", relays, due, offered)
}

// capProbeOffer offers model of id to the background probes, and says
// whether a place in the queue was taken — one for the same model waits
// already, a full queue takes none, and a process with no probe loop or
// AutoCapProbe off takes none at all. The next plan that lacks the model
// offers it again.
func capProbeOffer(id, model string) bool {
	if !capProbes.looping.Load() || !settings.Shared().AutoCapProbeOn() {
		return false
	}
	k := capProbeKey{id, model}
	capProbes.Lock()
	defer capProbes.Unlock()
	if capProbes.queued[k] || len(capProbes.wait) >= capProbeQueueMost {
		return false
	}
	capProbes.queued[k] = true
	capProbes.wait = append(capProbes.wait, k)
	wakeCapProbe()
	return true
}

// resetCapProbes empties the queue, the records and the budget's counts: a
// test starts as a fresh process does, the package's tests sharing provider
// ids otherwise (resetScores' way).
func resetCapProbes() {
	capProbes.Lock()
	capProbes.queued = map[capProbeKey]bool{}
	capProbes.wait = nil
	capProbes.recs = map[capProbeKey]capProbeRecord{}
	capProbes.asking = 0
	capProbes.tenMin = nil
	capProbes.day, capProbes.dayN, capProbes.daySaid, capProbes.dirty = "", 0, false, false
	capProbes.Unlock()
	capProbes.looping.Store(false)
}

// capProbesDue takes the offers whose turn has come and asks each on its
// own goroutine, and says when the next turn is: a slot taken by a probe
// under way, the ten minutes' room, the day's budget, the model's own
// gates (capProbeDueNow). An offer whose gates say not now is let go of —
// the next plan that lacks the model offers it again; one whose ten
// minutes or day are spent waits where it is.
func capProbesDue(ctx context.Context, asks *sync.WaitGroup, now time.Time) (next time.Time) {
	if !settings.Shared().AutoCapProbeOn() {
		return next
	}
	// the day's first turn sweeps this computer's relays (sweepRelayProbes),
	// before the lock: it walks the providers. A model asked today is not
	// offered again, so this costs one walk a day.
	capProbes.Lock()
	rolled := capProbes.day != now.Format("2006-01-02")
	capProbes.Unlock()
	if rolled {
		sweepRelayProbes(now)
	}
	capProbes.Lock()
	defer capProbes.Unlock()
	if rolled {
		capProbes.day, capProbes.dayN, capProbes.daySaid = now.Format("2006-01-02"), 0, false
		capProbes.dirty = true
	}
	capProbes.tenMin = slices.DeleteFunc(capProbes.tenMin, func(t time.Time) bool { return now.Sub(t) >= 10*time.Minute })
	for i := 0; i < len(capProbes.wait) && capProbes.asking < capProbeAtOnce; {
		k := capProbes.wait[i]
		if r, has := capProbes.recs[k]; !capProbeDueNow(r, has, now) {
			// not its turn: let it go, the next plan that lacks the model
			// offers it again
			capProbes.wait = slices.Delete(capProbes.wait, i, i+1)
			delete(capProbes.queued, k)
			continue
		}
		if len(capProbes.tenMin) >= capProbeTenMin {
			if at := capProbes.tenMin[0].Add(10 * time.Minute); next.IsZero() || at.Before(next) {
				next = at
			}
			break
		}
		if capProbes.dayN >= capProbeADay {
			if !capProbes.daySaid {
				log.Printf("cap probe: %d asked today, the day's budget is spent; %d model(s) wait for tomorrow", capProbeADay, len(capProbes.wait))
				capProbes.daySaid = true
			}
			if at := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Add(24 * time.Hour); next.IsZero() || at.Before(next) {
				next = at
			}
			break
		}
		capProbes.wait = slices.Delete(capProbes.wait, i, i+1)
		capProbes.asking++
		capProbes.tenMin = append(capProbes.tenMin, now)
		capProbes.dayN++
		capProbes.dirty = true
		asks.Add(1)
		go func(k capProbeKey) {
			defer asks.Done()
			capProbeAsk(ctx, k)
		}(k)
	}
	return next
}

// capProbeAsk asks one model what it can do (capProbeOne), swapped in
// tests.
var capProbeAsk = capProbeOne

var capProbeWake = make(chan struct{}, 1)

func wakeCapProbe() {
	select {
	case capProbeWake <- struct{}{}:
	default:
	}
}

// keepProbingCaps asks the offered models as their turns come, until ctx
// ends, and keeps what was made. Only the magpie serving the gateway runs
// it (WhileServing), and only while it runs are offers taken.
func keepProbingCaps(ctx context.Context) {
	capProbes.looping.Store(true)
	defer capProbes.looping.Store(false)
	var asks sync.WaitGroup
	defer func() {
		asks.Wait()
		saveCapProbes()
	}()
	t := time.NewTimer(time.Hour)
	defer t.Stop()
	for {
		next := capProbesDue(ctx, &asks, time.Now())
		wait := time.Hour
		if !next.IsZero() {
			wait = max(time.Until(next), 0)
		}
		t.Reset(wait)
		select {
		case <-ctx.Done():
			return
		case <-capProbeWake:
		case <-t.C:
		}
	}
}

func init() {
	WhileServing = append(WhileServing, keepProbingCaps)
}

// capProbeOne asks one model what it can do and what it says it is, as the
// editor's TestModelsAll does, and keeps what settles. A probe that fails
// is no route's and no health score's: the provider's test path notes
// neither. A model no longer there to ask — its provider gone, or turned
// off — gives the slot it took back (capProbeDropped): a slot never given
// back would stop the loop's turns for good once two had piled up.
func capProbeOne(ctx context.Context, k capProbeKey) {
	p, err := provider.Find(k.id)
	switch {
	case err != nil:
		// the provider is gone since it was offered: nothing asked,
		// nothing kept
		log.Printf("cap probe: %s/%s not asked: %v", k.id, k.model, err)
		capProbeDropped(k)
		return
	case p.Off:
		// turned off since: on again, the next plan that lacks the model
		// offers it
		log.Printf("cap probe: %s/%s not asked: %s is off", k.id, k.model, k.id)
		capProbeDropped(k)
		return
	}
	c, done := context.WithTimeout(ctx, capProbeWait)
	rs := p.TestModelsAll(c, []string{k.model})
	done()
	r := rs[0]
	ok, said := false, ""
	switch {
	case ctx.Err() != nil:
		said = "magpie stopped asking"
	case !r.OK:
		said = cmp.Or(r.Error, "no answer")
	case r.Caps == nil:
		// the endpoint answered and settled no letter (an OpenCode free
		// tier's tools, Gemini's stream): nothing to keep
		said = "it answered, and settled no letter"
	default:
		caps := capCapsOf(r.Caps)
		// the self-report goes with the letters, so the Doctor reads what
		// the model says after a restart too (review relay-5)
		caps.Identity = r.Identity
		err = provider.SetCaps(k.id, map[string]provider.ModelCaps{k.model: caps})
		if err == nil {
			ok, said = true, capSaid(caps)
		} else {
			said = err.Error()
		}
	}
	capProbesDone(k, ok, said, r.Identity)
}

// capCapsOf is what a probe's answer settled, as the provider keeps it:
// the letters it said, none for a tag it said nothing of (capability.go's
// ModelCaps, Result.Caps' shape).
func capCapsOf(said map[string]string) provider.ModelCaps {
	return provider.ModelCaps{Tools: said["tools"], Vision: said["vision"], Stream: said["stream"]}
}

// capProbesDone takes in what the probe of k made — the letters it settled
// or the words it failed with — and when the next may go. One line in the
// log, the record kept, the offer let go of, the loop woken for the next
// turn.
func capProbesDone(k capProbeKey, ok bool, said string, identity ...string) {
	id := ""
	if len(identity) > 0 {
		id = identity[0]
	}
	// a vendor may echo the key a probe was signed with in the words it
	// said or in the model's self-report: both are washed before they are
	// kept, logged or shown (provider.safeResults washes a test's answer
	// already; this is the record's own guard), and the record says they
	// were washed, so a file read later knows they can be kept
	said, id = redact.Scrub(said), redact.Scrub(id)
	now := time.Now()
	capProbes.Lock()
	was := capProbes.recs[k]
	capProbes.Unlock()
	r := capProbeRecord{At: now, OK: ok, Said: said, Identity: id, Washed: true}
	if ok {
		// a model that keeps its letters is asked less and less often: a
		// day, then three, then a week, then a fortnight (capProbeLadder)
		r.Streak = was.Streak + 1
		r.Interval = capProbeRung(r.Streak)
		log.Printf("cap probe: %s/%s settled %s; asked again in %s", k.id, k.model, said, r.Interval)
	} else {
		// a failure drops it back to the bottom of the ladder, and its own
		// backoff on top of that
		r.Fails = was.Fails + 1
		r.Next = now.Add(capProbeBackoff(r.Fails))
		r.Interval = capProbeLadder[0]
		log.Printf("cap probe: %s/%s failed: %s; asked again in %s", k.id, k.model, said, capProbeBackoff(r.Fails))
	}
	capProbes.Lock()
	capProbes.recs[k] = r
	capProbes.asking--
	capProbes.dirty = true
	capProbes.Unlock()
	saveCapProbes()
	deleteQueued(k)
	wakeCapProbe()
}

// deleteQueued lets go of the offer once taken: asked or dropped, the next
// plan that lacks the model offers it again.
func deleteQueued(k capProbeKey) {
	capProbes.Lock()
	delete(capProbes.queued, k)
	capProbes.Unlock()
}

// capProbeDropped is the turn a model no longer there to ask ends with:
// the slot it took is given back (capProbesDone's asking--, which its two
// early ways out of capProbeOne skip), the offer let go of, the loop
// woken for the next turn. Nothing was asked, so nothing is recorded —
// no failure, no backoff — and the day's count stays as the dispatch made
// it: the offer had its place in the day, whatever came of it.
func capProbeDropped(k capProbeKey) {
	capProbes.Lock()
	capProbes.asking--
	capProbes.Unlock()
	deleteQueued(k)
	wakeCapProbe()
}

// capSaid is what a probe settled, as the pickers' letters spell it: T
// tools, V vision, S streaming, ticked or crossed, and the tags it settled
// only.
func capSaid(c provider.ModelCaps) string {
	said := ""
	for _, t := range []struct{ l, v string }{{"T", c.Tools}, {"V", c.Vision}, {"S", c.Stream}} {
		if t.v != "yes" && t.v != "no" {
			continue
		}
		mark := "✗"
		if t.v == "yes" {
			mark = "✓"
		}
		if said != "" {
			said += " "
		}
		said += t.l + mark
	}
	return said
}

// CapProbeState is what the background probes have of one provider, as the
// Providers page reads it beside the letters a Test capabilities run
// settled: how many of its models wait in the queue, and each one's last
// probe — when, and what it settled.
type CapProbeState struct {
	Queued int                   `json:"queued"`
	Models map[string]CapProbeAt `json:"models,omitempty"`
}

// CapProbeAt is one model's last probe: when it was asked, whether it
// settled letters, and what they say.
type CapProbeAt struct {
	At       time.Time     `json:"at,omitzero"`
	OK       bool          `json:"ok"`
	Said     string        `json:"said,omitempty"`
	Streak   int           `json:"streak,omitempty"`
	Interval time.Duration `json:"interval,omitzero"`
	// Identity is what the model said it is (a self-report, for the
	// Doctor), and IdentityMatch provider.CompareIdentity's verdict on it:
	// "same", "different" or "unknown". The verdict is Go's so the window
	// reads one comparison, not one of its own (review relay-5).
	Identity      string `json:"identity,omitempty"`
	IdentityMatch string `json:"identityMatch,omitempty"`
}

// CapProbeOf is the state above for id.
func CapProbeOf(id string) CapProbeState {
	capProbes.Lock()
	defer capProbes.Unlock()
	out := CapProbeState{}
	for _, k := range capProbes.wait {
		if k.id == id {
			out.Queued++
		}
	}
	for k, r := range capProbes.recs {
		if k.id != id {
			continue
		}
		if out.Models == nil {
			out.Models = map[string]CapProbeAt{}
		}
		at := CapProbeAt{At: r.At, OK: r.OK, Said: r.Said, Streak: r.Streak, Interval: r.Interval, Identity: r.Identity}
		if r.Identity != "" {
			at.IdentityMatch = provider.CompareIdentity(k.model, r.Identity)
		}
		out.Models[k.model] = at
	}
	return out
}
