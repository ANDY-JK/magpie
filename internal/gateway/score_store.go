package gateway

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// The scores a restart would otherwise begin again: the health records
// (health.go), the 24h counters a provider's stability is judged from and
// how long each has read stable (stability.go). rests.json keeps the day
// rests (rest_store.go); scores.json keeps these beside it, read back
// once at New (loadScores) and written by a saver that looks in every
// scoresEvery (markScores wakes it) and at the ends FlushScores is called
// at. Never on the request's path: noting a score or counting a rest only
// wakes the saver, and the write is one small file, renamed over the old
// one as rests.json's is.

// scoresPath is the file the scores are kept in.
func scoresPath() string { return filepath.Join(filepath.Dir(provider.Path()), "scores.json") }

// scoresEvery is how far apart the saver's looks are: a change waits at
// most this long for its file, and the exit's FlushScores doesn't wait.
const scoresEvery = 10 * time.Minute

// scoresKeep is how many entries of one table the file holds, the
// freshest: the health table can sit over its own sweep line in memory
// (a table whose every entry is active finds nothing to sweep), and the
// file holds the line rather than growing with it.
const scoresKeep = 4096

// counterWindow is how long the 24h counters' window runs before it
// starts over: the day a judgment reads is the window since lastReset,
// started over in place when it is over, never decayed per entry.
const counterWindow = 24 * time.Hour

// savedScore is a health record as scores.json has it.
type savedScore struct {
	Wins float64   `json:"wins"`
	Loss float64   `json:"loss"`
	Run  int       `json:"run,omitempty"`
	At   time.Time `json:"at,omitzero"`
}

// savedCounter is a 24h counter as scores.json has it.
type savedCounter struct {
	Attempts    int       `json:"attempts24h"`
	Fails       int       `json:"fails24h"`
	HardRests   int       `json:"hardRests24h"`
	Substituted int       `json:"substituted24h,omitempty"`
	Refusals    int       `json:"refusals24h,omitempty"`
	LastReset   time.Time `json:"lastReset,omitzero"`
}

// savedScores is scores.json's shape.
type savedScores struct {
	Health      map[string]savedScore   `json:"health,omitempty"`
	Counters    map[string]savedCounter `json:"counters,omitempty"`
	StableSince map[string]time.Time    `json:"stableSince,omitempty"`
}

// scoreCounter is a rest id's 24h counters: the attempts its observations
// made (noteID's own counting, noteStable and noteUnstable alike), the
// failures among them, and the provider's hard rests (noteHardRest). The
// hard rests are counted by the provider alone: the judgment is a
// provider's, and a day out of one key's or account's allowance is its
// provider's record all the same, so its entry is keyed by the provider
// id itself (providerOfScoreKey cuts both shapes back to it).
type scoreCounter struct {
	attempts  int
	fails     int
	hardRests int
	// substituted is how many answers in the window came back under
	// another model than the one asked for (scoreSubstituted): a vendor
	// swapping what it serves, counted apart from failures, which it is
	// not — the answer came.
	substituted int
	// refusals is how many requests in the window the vendor's safety
	// filter refused before anything was said (scoreRefused): counted
	// apart from failures, which it is not — nothing is wrong with the
	// seat, the request was what was refused — and read as the process's
	// refusals24h (process_stats.go).
	refusals  int
	lastReset time.Time
}

var scoreCounters = struct {
	sync.Mutex
	m map[string]scoreCounter
}{m: map[string]scoreCounter{}}

// stableSince keeps when a provider first read stable, for as long as it
// goes on reading so (stability.go): standing stable stableForGuardian
// makes it fit to be a routing group's guardian.
var stableSince = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

// providerOfScoreKey is the provider a counter is a record of: the rest
// key or rest id cut to the provider it rests by (providerOfRestID), a
// whole-provider rest (blockedKey, id+"*") with its marker off.
func providerOfScoreKey(k string) string {
	return providerOfRestID(strings.TrimSuffix(k, "*"))
}

// counterDue says c's window ran out.
func counterDue(c scoreCounter, now time.Time) bool {
	return !c.lastReset.IsZero() && now.Sub(c.lastReset) >= counterWindow
}

// scoreNoted counts one observation of the model resting by id among the
// 24h counters: an attempt, and a failure when ok is false. The attempts
// and fails are the health note's own (noteID's), which is what
// stability.go judges a provider by.
func scoreNoted(id string, ok bool) {
	if id == "" {
		return
	}
	now := time.Now()
	scoreCounters.Lock()
	c := scoreCounters.m[id]
	if counterDue(c, now) {
		c = scoreCounter{}
	}
	if c.lastReset.IsZero() {
		c.lastReset = now
	}
	c.attempts++
	if !ok {
		c.fails++
	}
	scoreCounters.m[id] = c
	scoreCounters.Unlock()
	markScores()
}

// scoreHardRest counts one hard rest of the provider the rest is kept by.
func scoreHardRest(id string, now time.Time) {
	if id == "" {
		return
	}
	scoreCounters.Lock()
	c := scoreCounters.m[id]
	if counterDue(c, now) {
		c = scoreCounter{}
	}
	if c.lastReset.IsZero() {
		c.lastReset = now
	}
	c.hardRests++
	scoreCounters.m[id] = c
	scoreCounters.Unlock()
	markScores()
}

// scoreSubstituted counts one answer that came back under another model
// than the one asked for (the request's try said Swapped, gateway.go): the
// vendor served something else, so the row and the routing's fidelity
// setting know how often this seat does it. It is no failure — the answer
// came — and it never rests a seat or moves its health.
func scoreSubstituted(id string) {
	if id == "" || !settings.Shared().ModelFidelityKept() {
		return
	}
	now := time.Now()
	scoreCounters.Lock()
	c := scoreCounters.m[id]
	if counterDue(c, now) {
		c = scoreCounter{}
	}
	if c.lastReset.IsZero() {
		c.lastReset = now
	}
	c.substituted++
	scoreCounters.m[id] = c
	scoreCounters.Unlock()
	markScores()
}

// scoreRefused counts one refusal by the seat the rest is kept by (the
// candidate loop's, gateway.go): the vendor's safety filter refused the
// request before anything was said, and the request was asked again or
// handed to the agent as the refusal it is. It is no failure — nothing is
// wrong with the seat, and it never rests for one — and it is counted
// whatever the fidelity says: the process's refusals24h reads it
// (process_stats.go).
func scoreRefused(id string) {
	if id == "" {
		return
	}
	now := time.Now()
	scoreCounters.Lock()
	c := scoreCounters.m[id]
	if counterDue(c, now) {
		c = scoreCounter{}
	}
	if c.lastReset.IsZero() {
		c.lastReset = now
	}
	c.refusals++
	scoreCounters.m[id] = c
	scoreCounters.Unlock()
	markScores()
}

// substitutedSeats is how many swaps each candidate's model has had in the
// window, read under one lock: the routing's avoid setting fills its seats
// from one snapshot, not a lock per candidate.
func substitutedSeats(cs []candidate) map[string]int {
	now := time.Now()
	scoreCounters.Lock()
	defer scoreCounters.Unlock()
	var out map[string]int
	for _, c := range cs {
		id := c.restID()
		if _, seen := out[id]; seen {
			continue
		}
		counter := scoreCounters.m[id]
		if counterDue(counter, now) || counter.substituted == 0 {
			continue
		}
		if out == nil {
			out = map[string]int{}
		}
		out[id] = counter.substituted
	}
	return out
}

// resetScores empties the counters and the stableSinces: a test starts as
// a fresh process does, the package's tests sharing provider ids
// otherwise. The health table's own reset is resetHealth.
func resetScores() {
	scoreCounters.Lock()
	scoreCounters.m = map[string]scoreCounter{}
	scoreCounters.Unlock()
	stableSince.Lock()
	stableSince.m = map[string]time.Time{}
	stableSince.Unlock()
}

var scoreSaverStart sync.Once

// markScores says a score changed: the saver's next look writes the file.
// Noting never writes — the request's path only wakes the saver, and a
// process that never notes never starts it, nor has a flush of its own to
// make: FlushScores in a command that built no gateway has nothing of its
// own to save, and the file another magpie kept stands.
func markScores() {
	scoresSaving.Lock()
	scoresSaving.pending = true
	scoresSaving.Unlock()
	scoreSaverStart.Do(func() {
		go func() {
			t := time.NewTicker(scoresEvery)
			defer t.Stop()
			for range t.C {
				flushScores()
			}
		}()
	})
}

var scoresSaving struct {
	sync.Mutex
	// pending is what this process noted and hasn't written: a flush
	// without it writes nothing, so a command ending on a signal doesn't
	// lay its empty tables over the scores a magpie before it kept
	// (servedFlush's way, served.go)
	pending bool
	// last is what was written to path, so that an unchanged set isn't
	// written again (saveRests' way)
	path string
	last string
}

// flushScores writes the scores a magpie started again goes on with.
// Without something of this process's own waiting, it writes nothing; with
// HealthPersist off it writes nothing either: the scores are memory alone.
// Called by the saver and at the ends FlushScores is called at.
func flushScores() {
	scoresSaving.Lock()
	if !scoresSaving.pending {
		scoresSaving.Unlock()
		return
	}
	scoresSaving.Unlock()
	if !settings.Load().HealthPersistOn() {
		return
	}
	path := scoresPath()
	out := savedScores{
		Health:      map[string]savedScore{},
		Counters:    map[string]savedCounter{},
		StableSince: map[string]time.Time{},
	}
	modelHealth.Lock()
	for k, h := range modelHealth.m {
		out.Health[k] = savedScore{Wins: h.wins, Loss: h.loss, Run: h.run, At: h.at}
	}
	modelHealth.Unlock()
	scoreCounters.Lock()
	for k, c := range scoreCounters.m {
		out.Counters[k] = savedCounter{Attempts: c.attempts, Fails: c.fails, HardRests: c.hardRests, Substituted: c.substituted, Refusals: c.refusals, LastReset: c.lastReset}
	}
	scoreCounters.Unlock()
	stableSince.Lock()
	for k, t := range stableSince.m {
		out.StableSince[k] = t
	}
	stableSince.Unlock()
	keepFreshest(out.Health, func(s savedScore) time.Time { return s.At })
	keepFreshest(out.Counters, func(c savedCounter) time.Time { return c.LastReset })
	keepFreshest(out.StableSince, func(t time.Time) time.Time { return t })
	b, err := json.Marshal(out)
	if err != nil {
		return
	}
	scoresSaving.Lock()
	defer scoresSaving.Unlock()
	// a mark landing while the tables above were being copied set pending
	// again after this flush looked: keep it, so what the snapshot missed
	// is still waiting and the next flush — the saver's or the exit's —
	// writes it (served.go clears before its copy, in the one section;
	// this keeps the mark instead of holding scoresSaving over the table
	// locks the copy takes). A flush that cleared outright would leave a
	// mark neither in the file nor pending, and the exit's flush with
	// nothing left to write
	dirty := scoresSaving.pending
	if scoresSaving.path == path && scoresSaving.last == string(b) {
		scoresSaving.pending = dirty // what we'd write is what we wrote
		return
	}
	if len(out.Health) == 0 && len(out.Counters) == 0 && len(out.StableSince) == 0 {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			scoresSaving.path, scoresSaving.last = path, string(b)
			scoresSaving.pending = dirty
			return // none kept, none to write
		}
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return // kept waiting: the saver's next look tries again
	}
	target, err := edit.Target(path) // a symlink stays, its target written
	if err != nil {
		return
	}
	tmp := target + ".magpie-tmp"
	if os.WriteFile(tmp, b, 0o600) != nil {
		return
	}
	if steady.Rename(tmp, target) != nil {
		os.Remove(tmp)
		return
	}
	scoresSaving.path, scoresSaving.last = path, string(b)
	scoresSaving.pending = dirty
}

// keepFreshest cuts m to scoresKeep entries, the newest by when: a table
// can sit over its line in memory, and the file holds the line.
func keepFreshest[T any](m map[string]T, when func(T) time.Time) {
	if len(m) <= scoresKeep {
		return
	}
	type kept struct {
		key string
		t   time.Time
	}
	all := make([]kept, 0, len(m))
	for k, v := range m {
		all = append(all, kept{k, when(v)})
	}
	slices.SortFunc(all, func(a, b kept) int { return b.t.Compare(a.t) })
	for _, e := range all[scoresKeep:] {
		delete(m, e.key)
	}
}

// FlushScores is flushScores, for the ends the gateway's own isn't: a
// signal's (cli/signals.go) and a handover's (gui/handover.go), where the
// next magpie reads its file before this one has gone.
func FlushScores() { flushScores() }

// scoresLoaded: the paths whose file this process read already, read once
// each: a test's HOME is its own (restsLoaded's way).
var scoresLoaded = struct {
	sync.Mutex
	from map[string]bool
}{from: map[string]bool{}}

// loadScores reads the scores a magpie before this one kept, once for
// each file, at New. A health record is decayed by the restart's gap, as
// any age is; a record this process has already stands over the file's; a
// counter whose window ran out while magpie was off is let go. A file
// that can't be read or parsed adds nothing, and the next change writes
// it anew — said either way, a scores.json gone unread is the scores
// begun again, which is what the switch off keeps on purpose. With
// HealthPersist off nothing is read: the scores are memory alone.
func loadScores() {
	if !settings.Load().HealthPersistOn() {
		return
	}
	path := scoresPath()
	scoresLoaded.Lock()
	defer scoresLoaded.Unlock()
	if scoresLoaded.from[path] {
		return
	}
	scoresLoaded.from[path] = true
	b, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) { // a first run has no file: nothing said
			log.Printf("scores.json: unreadable, the scores kept in memory alone: %v", err)
		}
		return
	}
	var saved savedScores
	if err := json.Unmarshal(b, &saved); err != nil {
		log.Printf("scores.json: unparsable, the scores kept in memory alone: %v", err)
		return
	}
	now := time.Now()
	loaded := 0
	modelHealth.Lock()
	for k, v := range saved.Health {
		if _, ok := modelHealth.m[k]; ok {
			continue
		}
		modelHealth.m[k] = healthPoint{wins: v.Wins, loss: v.Loss, run: v.Run, at: v.At}.decayed(now)
		loaded++
	}
	modelHealth.Unlock()
	scoreCounters.Lock()
	for k, v := range saved.Counters {
		if _, ok := scoreCounters.m[k]; ok {
			continue
		}
		c := scoreCounter{attempts: v.Attempts, fails: v.Fails, hardRests: v.HardRests, substituted: v.Substituted, refusals: v.Refusals, lastReset: v.LastReset}
		if counterDue(c, now) {
			continue
		}
		scoreCounters.m[k] = c
		loaded++
	}
	scoreCounters.Unlock()
	stableSince.Lock()
	for k, t := range saved.StableSince {
		if _, ok := stableSince.m[k]; !ok {
			stableSince.m[k] = t
			loaded++
		}
	}
	stableSince.Unlock()
	// what was read is this process's own now, decayed by the gap and
	// shorn of the windows that ran out: the next flush writes it back,
	// so a magpie that noted nothing all the same leaves the file as it
	// found it aged
	if loaded > 0 {
		markScores()
	}
}
