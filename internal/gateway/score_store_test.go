package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// restartScores is a magpie started again: what the score tables held is
// gone, and the file is read as New reads it.
func restartScores() {
	modelHealth.Lock()
	modelHealth.m = map[string]healthPoint{}
	modelHealth.Unlock()
	scoreCounters.Lock()
	scoreCounters.m = map[string]scoreCounter{}
	scoreCounters.Unlock()
	stableSince.Lock()
	stableSince.m = map[string]time.Time{}
	stableSince.Unlock()
	scoresLoaded.Lock()
	scoresLoaded.from = map[string]bool{}
	scoresLoaded.Unlock()
	scoresSaving.Lock()
	scoresSaving.pending = false
	scoresSaving.path, scoresSaving.last = "", ""
	scoresSaving.Unlock()
	loadScores()
}

// The scores a magpie started again goes on with: the health record aged
// by the restart's gap as any age is, the 24h counters as they stood, the
// stableSince with them. rests.json's way, one file beside providers.json
// (rest_store.go), written by flushScores the saver calls.
func TestScoresOutliveRestart(t *testing.T) {
	fresh(t)
	s := New()
	key := keyedOpenAI(t)
	noteStable(key)
	noteStable(key)
	noteUnstable(key)
	// a day out of credit: a hard rest, counted by the provider
	if r := s.restAfter(key, http.StatusPaymentRequired, http.Header{}, []byte(openAICreditsGone)); r.By != "credit" {
		t.Fatalf("fixture: the credit refusal rests by %s, want credit", r.By)
	}
	// the record an hour older than its write, so the read-back's decay
	// has something to say: two answers and a failure age by two
	// half-lives while magpie was off
	modelHealth.Lock()
	h := modelHealth.m[key.restID()]
	h.at = h.at.Add(-time.Hour)
	modelHealth.m[key.restID()] = h
	modelHealth.Unlock()
	// stable since an hour before: read back as it stood
	stableSince.Lock()
	since := time.Now().Add(-time.Hour)
	stableSince.m["openai"] = since
	stableSince.Unlock()

	flushScores()
	b, err := os.ReadFile(scoresPath())
	if err != nil {
		t.Fatal(err)
	}
	var saved savedScores
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if c := saved.Counters["openai/gpt-x"]; c.Attempts != 3 || c.Fails != 1 {
		t.Fatalf("the model's counter: %+v, want 3 attempts, 1 failure", c)
	}
	if c := saved.Counters["openai"]; c.HardRests != 1 {
		t.Fatalf("the provider's hard rests: %+v, want 1", c)
	}
	if !saved.StableSince["openai"].Equal(since) {
		t.Fatalf("the file's stable since is %v, want %v", saved.StableSince["openai"], since)
	}

	restartScores()
	h, ok := modelHealth.m[key.restID()]
	if !ok {
		t.Fatal("after a restart the model has no health record")
	}
	// aged by the hour the file kept: each count a quarter of itself,
	// give or take the moment's own decay since the read
	if h.wins < 0.45 || h.wins > 0.55 || h.loss < 0.2 || h.loss > 0.3 {
		t.Fatalf("after a restart: wins %v, loss %v, want a quarter of 2 and 1", h.wins, h.loss)
	}
	scoreCounters.Lock()
	c := scoreCounters.m["openai/gpt-x"]
	hard := scoreCounters.m["openai"]
	scoreCounters.Unlock()
	if c.attempts != 3 || c.fails != 1 {
		t.Fatalf("after a restart the counter is %+v, want 3 attempts, 1 failure", c)
	}
	if hard.hardRests != 1 {
		t.Fatalf("after a restart the provider's hard rests are %d, want 1", hard.hardRests)
	}
	stableSince.Lock()
	got := stableSince.m["openai"]
	stableSince.Unlock()
	if !got.Equal(since) {
		t.Fatalf("the stable since read back as %v, want %v", got, since)
	}
}

// Noting a score never writes: the request's path only wakes the saver,
// and the file is written by the saver's look or the exit's flush.
func TestScoresWaitForTheirSaver(t *testing.T) {
	fresh(t)
	New()
	noteID("wait/m", true)
	if _, err := os.Stat(scoresPath()); !os.IsNotExist(err) {
		t.Fatal("noting wrote before the saver's turn")
	}
	FlushScores()
	if _, err := os.Stat(scoresPath()); err != nil {
		t.Fatalf("the exit's flush wrote nothing: %v", err)
	}
}

// A command that built no gateway — chat, models, quota, sign in: every
// one ends on a signal with the handler installed (endProbesOnSignal) —
// has no scores of its own. Its flush lays nothing over the file a magpie
// before it kept: empty tables, nothing pending, the file stands, and the
// magpie serving goes on from what it wrote.
func TestFlushWithoutScoresKeepsTheFile(t *testing.T) {
	fresh(t)
	if err := os.MkdirAll(filepath.Dir(scoresPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	before := []byte(`{"health":{"keep/m":{"wins":9,"loss":1}},"counters":{"keep/m":{"attempts24h":50}},"stableSince":{"keep":"2026-11-18T00:00:00Z"}}`)
	if err := os.WriteFile(scoresPath(), before, 0o600); err != nil {
		t.Fatal(err)
	}
	// no New, so no loadScores: the tables are empty and nothing is
	// pending, as a CLI command's are
	scoresSaving.Lock()
	scoresSaving.pending = false
	scoresSaving.Unlock()
	FlushScores()
	b, err := os.ReadFile(scoresPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, before) {
		t.Fatalf("the flush rewrote the file a magpie before kept: %s", b)
	}
}

// A flush that had something pending may not clear it outright: a mark can
// land while the tables are being copied — after the flush looked, before
// it writes — and the clear keeps it, so the next flush, the saver's or
// the exit's, writes what that snapshot missed. Pinned here because the
// race itself is a window of microseconds: with the clear outright, the
// exit's flush could take the last mark's flag and leave the file short of
// it until the same model was noted again.
func TestFlushKeepsAPendingItDidNotCopy(t *testing.T) {
	fresh(t)
	New()
	noteID("pin/m", true)
	if !scoresPending() {
		t.Fatal("fixture: the note left nothing pending")
	}
	FlushScores()
	if !scoresPending() {
		t.Fatal("the flush cleared a pending it may not have copied")
	}
	b, err := os.ReadFile(scoresPath())
	if err != nil {
		t.Fatal(err)
	}
	var saved savedScores
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Counters["pin/m"].Attempts != 1 {
		t.Fatalf("the file says %+v, want the note", saved.Counters["pin/m"])
	}
}

// scoresPending is scoresSaving.pending, for the pin above.
func scoresPending() bool {
	scoresSaving.Lock()
	defer scoresSaving.Unlock()
	return scoresSaving.pending
}

// A mark landing while a flush is copying the tables must survive that
// flush: the flush writes its snapshot and keeps the mark pending, so the
// next flush — the saver's or the exit's — brings the file up to the
// tables. Noted in a storm with flushes running beside it, then quiesced
// and flushed once more, the file says what the tables say.
func TestScoresFlushKeepsAMarkItRaced(t *testing.T) {
	fresh(t)
	New()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { // the saver's looks, beside the noting
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				flushScores()
				runtime.Gosched()
			}
		}
	}()
	for i := 0; i < 500; i++ {
		noteID(fmt.Sprintf("race/m%d", i%7), i%5 != 0)
		if i%25 == 0 {
			FlushScores() // the exit's flush, beside the noting
		}
	}
	close(stop)
	<-done
	FlushScores() // the last one, after all is quiet
	b, err := os.ReadFile(scoresPath())
	if err != nil {
		t.Fatal(err)
	}
	var saved savedScores
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	scoreCounters.Lock()
	defer scoreCounters.Unlock()
	for k, c := range scoreCounters.m {
		got := saved.Counters[k]
		if got.Attempts != c.attempts || got.Fails != c.fails {
			t.Fatalf("%s: the file says %d attempts, %d failures; the tables say %d, %d",
				k, got.Attempts, got.Fails, c.attempts, c.fails)
		}
	}
}

// A table over its line is written under it, the freshest kept: the file
// holds the line, not the table's growth.
func TestScoresFileKeepsTheFreshest(t *testing.T) {
	fresh(t)
	New()
	now := time.Now()
	modelHealth.Lock()
	for i := 0; i < scoresKeep+10; i++ {
		modelHealth.m[fmt.Sprintf("p%d/m", i)] = healthPoint{wins: 1, at: now.Add(time.Duration(i) * time.Second)}
	}
	modelHealth.Unlock()
	scoreCounters.Lock()
	for i := 0; i < scoresKeep+10; i++ {
		scoreCounters.m[fmt.Sprintf("p%d/m", i)] = scoreCounter{attempts: 1, lastReset: now.Add(time.Duration(i) * time.Second)}
	}
	scoreCounters.Unlock()
	markScores() // the tables were filled by hand: the flush has its pending
	flushScores()
	b, err := os.ReadFile(scoresPath())
	if err != nil {
		t.Fatal(err)
	}
	var saved savedScores
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Health) != scoresKeep || len(saved.Counters) != scoresKeep {
		t.Fatalf("the file holds %d health and %d counters, want the line's %d each",
			len(saved.Health), len(saved.Counters), scoresKeep)
	}
	if _, ok := saved.Health["p0/m"]; ok {
		t.Fatal("a health record past the line was kept")
	}
	if _, ok := saved.Health[fmt.Sprintf("p%d/m", scoresKeep+9)]; !ok {
		t.Fatal("the freshest health record was cut")
	}
	if _, ok := saved.Counters["p0/m"]; ok {
		t.Fatal("a counter past the line was kept")
	}
	if _, ok := saved.Counters[fmt.Sprintf("p%d/m", scoresKeep+9)]; !ok {
		t.Fatal("the freshest counter was cut")
	}
}

// With HealthPersist off the scores are memory alone: nothing written,
// and a file a magpie before kept isn't read back.
func TestScoresStayMemoryWithoutHealthPersist(t *testing.T) {
	fresh(t)
	New()
	off := false
	st := settings.Load()
	st.HealthPersist = &off
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	noteID("off/m", true)
	FlushScores()
	if _, err := os.Stat(scoresPath()); !os.IsNotExist(err) {
		t.Fatal("the flush wrote with the switch off")
	}
	// a file a magpie before the switch kept: not read back either
	if err := os.MkdirAll(filepath.Dir(scoresPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scoresPath(), []byte(`{"health":{"off/m":{"wins":9,"loss":1}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	restartScores()
	if _, ok := modelHealth.m["off/m"]; ok {
		t.Fatal("the scores were read back with the switch off")
	}
}

// A counter is a record of its provider: the model's own (id/model), a
// key's (id#key/model), an account's (id@user/model) and a whole
// provider's rest (id*) all name it, and never by a prefix.
func TestProviderOfScoreKeyCutsToTheProvider(t *testing.T) {
	for _, c := range []struct{ key, want string }{
		{"openai", "openai"},
		{"openai/gpt-x", "openai"},
		{"openai#k1/gpt-x", "openai"},
		{"openai@me/gpt-x", "openai"},
		{"openai*", "openai"},
		{"ab/m", "ab"},
	} {
		if got := providerOfScoreKey(c.key); got != c.want {
			t.Errorf("providerOfScoreKey(%q) = %q, want %q", c.key, got, c.want)
		}
	}
}
