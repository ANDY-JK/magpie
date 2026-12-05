package usage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// logRecordsAt reads every record in path.
func logRecordsAt(t *testing.T, path string) []Record {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	defer f.Close()
	var out []Record
	rd := bufio.NewReaderSize(f, 64<<10)
	for {
		line, err := rd.ReadBytes('\n')
		if len(line) > 0 {
			var r Record
			if json.Unmarshal(line, &r) != nil {
				t.Fatalf("%s: %q", path, line)
			}
			out = append(out, r)
		}
		if err != nil {
			return out
		}
	}
}

// A rotation moves the records older than the windows the readers use to a
// dated file and keeps the rest in the active log: the Usage page's heatmap
// reads 53 weeks, its other periods 30 days, a key's window its own span,
// and the active log itself never starts from zero. Every record stays
// readable on disk.
func TestLogRotationKeepsTheWindowsReadersUse(t *testing.T) {
	pageHome(t)
	was := logMaxBytes
	logMaxBytes = 2048
	t.Cleanup(func() {
		logMaxBytes = was
		resetAppendsFailed()
		resetLogRotations()
		closeHeldLog()
	})
	resetAppendsFailed()
	resetLogRotations()

	now := time.Now()
	const oldN, heatN, monthN, weekN = 20, 10, 10, 10
	for i := 0; i < oldN; i++ { // older than every window the readers use, the heatmap's year included
		Append(Record{Time: now.AddDate(0, 0, -400), Agent: "old", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	for i := 0; i < heatN; i++ { // inside the heatmap's 53 weeks, outside the page's 30 days
		Append(Record{Time: now.AddDate(0, 0, -100), Agent: "heat", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	for i := 0; i < monthN; i++ { // inside the Usage page's 30-day period
		Append(Record{Time: now.AddDate(0, 0, -20), Agent: "month", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	for i := 0; i < weekN; i++ { // inside a key's week
		Append(Record{Time: now.Add(-time.Hour), Agent: "week", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	Flush()

	// the kept window is the readers' union: at least the heatmap's year,
	// whatever the page's own periods would move out of it
	keepFrom, err := logRetainSince(time.Now())
	if err != nil || keepFrom.After(heatmapSince(time.Now())) {
		t.Fatalf("logRetainSince = %v (err %v), want at or before the heatmap's %v", keepFrom, err, heatmapSince(time.Now()))
	}

	active := Load(time.Time{})
	if len(active) != heatN+monthN+weekN {
		t.Fatalf("the active log holds %d records, want the %d inside the windows", len(active), heatN+monthN+weekN)
	}
	for _, r := range active {
		if r.Agent == "old" {
			t.Fatalf("a record older than the retained window is still active: %+v", r)
		}
	}
	// The readers' windows: the Usage page's month, its heatmap's year, a
	// key's week, and the raw scan budget does from a window's start
	// (usage.Visit).
	if got := Summarize(Month).Calls; got != monthN+weekN {
		t.Fatalf("Summarize(30d) counts %d calls, want %d", got, monthN+weekN)
	}
	countVisit := func(since time.Time) int {
		n := 0
		Visit(since, func(Record) { n++ })
		return n
	}
	if got := countVisit(now.AddDate(0, 0, -30)); got != monthN+weekN {
		t.Fatalf("Visit(30d) sees %d calls, want %d", got, monthN+weekN)
	}
	if got := countVisit(heatmapSince(time.Now())); got != heatN+monthN+weekN {
		t.Fatalf("Visit(heatmap) sees %d calls, want the %d the heatmap's year keeps", got, heatN+monthN+weekN)
	}
	if got := countVisit(now.Add(-7 * 24 * time.Hour)); got != weekN {
		t.Fatalf("Visit(7d) sees %d calls, want %d", got, weekN)
	}

	// The old records are not lost: they are in a dated file beside the log.
	files, err := filepath.Glob(filepath.Join(filepath.Dir(Path()), "usage-*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("the log never rotated")
	}
	found := map[string]map[int]int{"old": {}, "heat": {}}
	for _, path := range files {
		for _, r := range logRecordsAt(t, path) {
			if _, in := found[r.Agent]; in {
				found[r.Agent][r.Input]++
			}
		}
	}
	if len(found["old"]) != oldN {
		t.Fatalf("%d of %d old records readable after rotation", len(found["old"]), oldN)
	}
	for i := 0; i < oldN; i++ {
		if found["old"][i] != 1 {
			t.Fatalf("old record %d read %d time(s)", i, found["old"][i])
		}
	}
	if len(found["heat"]) != 0 {
		t.Fatalf("%d heatmap-window records were rotated away", len(found["heat"]))
	}
	if files, rows := LogRotations(); files == 0 || rows != oldN {
		t.Fatalf("rotation counts: %d file(s), %d row(s); want the %d old records", files, rows, oldN)
	}
	if drops := AppendsFailed(); drops != 0 {
		t.Fatalf("%d records counted as dropped", drops)
	}
}

// A rotation that can't rename keeps the log and goes on writing it: the
// failure is counted and the records are not dropped, old or new.
func TestLogRotationFailureKeepsEveryRecord(t *testing.T) {
	pageHome(t)
	wasMax, wasRename := logMaxBytes, renameLog
	logMaxBytes = 1024
	renameLog = func(string, string) error { return errors.New("no rename here") }
	t.Cleanup(func() {
		logMaxBytes, renameLog = wasMax, wasRename
		resetAppendsFailed()
		resetLogRotations()
		closeHeldLog()
	})
	resetAppendsFailed()
	resetLogRotations()

	now := time.Now()
	const n = 20
	for i := 0; i < n; i++ {
		// the first record is an old one, so the attempt reaches the copy
		// the failing rename is about to spoil
		at := now.Add(-time.Hour)
		if i%2 == 0 {
			at = now.AddDate(0, 0, -400)
		}
		Append(Record{Time: at, Agent: "keep", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	Flush()
	if failures := LogRotateFailures(); failures == 0 {
		t.Fatal("a rotation that could not rename was not counted")
	}
	if files, rows := LogRotations(); files != 0 || rows != 0 {
		t.Fatalf("a failed rotation counted as done: %d files, %d rows", files, rows)
	}
	if drops := AppendsFailed(); drops != 0 {
		t.Fatalf("%d records counted as dropped", drops)
	}
	if recs := Load(time.Time{}); len(recs) != n {
		t.Fatalf("%d of %d records kept", len(recs), n)
	}
}

// When every record is inside the window the readers use, a rotation has
// nothing to move: it is skipped without paying a copy of the log, the log
// keeps growing, and no record is lost or hidden.
func TestLogRotationSkippedWithinRetention(t *testing.T) {
	pageHome(t)
	was := logMaxBytes
	wasSplit := splitLogFunc
	logMaxBytes = 1024
	// the writer goroutine sets this before the batch's Flush hands the
	// result back, so the plain read below is ordered
	splitCalled := false
	splitLogFunc = func(path string, keepFrom time.Time) (string, string, int64, int64, error) {
		splitCalled = true
		return splitLog(path, keepFrom)
	}
	t.Cleanup(func() {
		logMaxBytes = was
		splitLogFunc = wasSplit
		resetAppendsFailed()
		resetLogRotations()
		closeHeldLog()
	})
	resetAppendsFailed()
	resetLogRotations()

	const n = 30
	for i := 0; i < n; i++ {
		Append(Record{Time: time.Now().Add(-time.Hour), Agent: "recent", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	Flush()
	if skips := LogRotationSkips(); skips == 0 {
		t.Fatal("a rotation with nothing old enough was not reported")
	}
	if splitCalled {
		t.Fatal("the skipped rotation paid a copy of the log")
	}
	if files, rows := LogRotations(); files != 0 || rows != 0 {
		t.Fatalf("a skipped rotation counted as done: %d files, %d rows", files, rows)
	}
	if recs := Load(time.Time{}); len(recs) != n {
		t.Fatalf("%d of %d records kept", len(recs), n)
	}
	if drops := AppendsFailed(); drops != 0 {
		t.Fatalf("%d records counted as dropped", drops)
	}
}

// A rotation that leaves the log still over the limit has moved everything
// older than the kept window: another attempt at once would pay a whole copy
// of the log to move the minutes of records that have aged past the window
// since. The writer waits for the cooldown before it tries again.
func TestLogRotationCoolsDownWhileTheKeptWindowIsOverTheLimit(t *testing.T) {
	pageHome(t)
	was := logMaxBytes
	wasSplit := splitLogFunc
	logMaxBytes = 1 << 40 // stage the log with no rotation on the way
	// the writer goroutine sets this before the batch's Flush hands the
	// result back, so the plain read below is ordered
	splitCalled := false
	splitLogFunc = func(path string, keepFrom time.Time) (string, string, int64, int64, error) {
		splitCalled = true
		return splitLog(path, keepFrom)
	}
	t.Cleanup(func() {
		logMaxBytes = was
		splitLogFunc = wasSplit
		resetAppendsFailed()
		resetLogRotations()
		closeHeldLog()
	})
	resetAppendsFailed()
	resetLogRotations()

	now := time.Now()
	const oldN, keptN = 20, 40
	for i := 0; i < oldN; i++ { // older than the heatmap's year: what a rotation moves
		Append(Record{Time: now.AddDate(0, 0, -400), Agent: "old", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	for i := 0; i < keptN; i++ { // inside every window the readers use: kept, and over the limit
		Append(Record{Time: now.Add(-time.Hour), Agent: "kept", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	Flush()

	logMaxBytes = 2048
	resetLogRotations() // clear the counters and the retry, so the next crossing attempts
	splitCalled = false
	Append(Record{Time: now, Agent: "kept", Provider: "relay", Model: "m", Input: 99, Status: 200})
	Flush()
	if files, rows := LogRotations(); files != 1 || rows != oldN {
		t.Fatalf("%d rotation(s) moved %d row(s); want the %d old records moved once", files, rows, oldN)
	}
	if failures := LogRotateFailures(); failures != 0 {
		t.Fatalf("%d rotation failure(s)", failures)
	}
	if skips := LogRotationSkips(); skips != 0 {
		t.Fatalf("%d rotation attempt(s) were skipped on the way", skips)
	}

	// the kept records alone are over the limit now: the next crossing waits
	// for the cooldown instead of paying another copy
	splitCalled = false
	Append(Record{Time: now, Agent: "kept", Provider: "relay", Model: "m", Input: 98, Status: 200})
	Flush()
	if splitCalled {
		t.Fatal("the writer paid another copy while the kept window is over the limit")
	}
	if files, rows := LogRotations(); files != 1 || rows != oldN {
		t.Fatalf("a rotation ran during the cooldown: %d file(s), %d row(s)", files, rows)
	}
	if skips := LogRotationSkips(); skips != 0 {
		t.Fatalf("%d rotation attempt(s) ran during the cooldown", skips)
	}
	if drops := AppendsFailed(); drops != 0 {
		t.Fatalf("%d records counted as dropped", drops)
	}
	if recs := Load(time.Time{}); len(recs) != keptN+2 {
		t.Fatalf("%d records in the active log, want the %d kept ones", len(recs), keptN+2)
	}
}

// A successful rotation keeps the archives bounded: the dated usage-*.jsonl
// files it made that no longer fit usageArchivesMaxBytes are removed, the
// one the rotation just made stays, and files that are not archives are
// left alone. No reader loses a record: a rotation moves only records older
// than the earliest window any reader uses (env-3, P2-6).
func TestLogRotationPrunesOldArchives(t *testing.T) {
	pageHome(t)
	wasMax, wasArchives := logMaxBytes, usageArchivesMaxBytes
	logMaxBytes = 1           // every record crosses the limit: each write rotates
	usageArchivesMaxBytes = 0 // keep only the archive the rotation just made
	t.Cleanup(func() {
		logMaxBytes, usageArchivesMaxBytes = wasMax, wasArchives
		resetAppendsFailed()
		resetLogRotations()
		closeHeldLog()
	})
	resetAppendsFailed()
	resetLogRotations()

	dir := filepath.Dir(Path())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// ten archives the folder kept before, and files that are not archives
	from := time.Now().Add(-30 * 24 * time.Hour)
	old := map[string]bool{}
	for i := 0; i < 10; i++ {
		at := from.Add(time.Duration(i) * time.Minute)
		p := filepath.Join(dir, "usage-"+at.Format("20060102-150405")+".jsonl")
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), 1024), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		old[p] = true
	}
	others := []string{
		filepath.Join(dir, "usage-computer.json"),
		filepath.Join(dir, "usage-keep-123.tmp"),
	}
	for _, p := range others {
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now()
	const moved = 40
	for i := 0; i < moved; i++ {
		Append(Record{Time: now.AddDate(0, 0, -400), Agent: "old", Provider: "relay", Model: "m", Input: i, Status: 200})
	}
	Flush()
	if files, rows := LogRotations(); files == 0 || rows != moved {
		t.Fatalf("%d rotation(s) moved %d row(s), want the %d old records", files, rows, moved)
	}
	if failures := LogRotateFailures(); failures != 0 {
		t.Fatalf("%d rotation failure(s)", failures)
	}
	for p := range old {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("an archive beyond the cap was kept: %s (%v)", p, err)
		}
	}
	for _, p := range others {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("a file that is not an archive was removed: %s (%v)", p, err)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "usage-*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var made []string
	for _, p := range files {
		if !old[p] {
			made = append(made, p)
		}
	}
	if len(made) != 1 {
		t.Fatalf("%d archives made by the rotations survived, want the newest one: %v", len(made), made)
	}
	if recs := logRecordsAt(t, made[0]); len(recs) == 0 {
		t.Fatalf("the kept archive holds no record: %s", made[0])
	}
	if drops := AppendsFailed(); drops != 0 {
		t.Fatalf("%d records counted as dropped", drops)
	}
}

// The archive cap keeps the newest archives whose sizes fit, and the one the
// rotation just made whatever its size: older archives go, while the active
// log and files that are not archives stay (env-3, P2-6).
func TestPruneRotatedLogsKeepsWithinTheCap(t *testing.T) {
	dir := t.TempDir()
	was := usageArchivesMaxBytes
	usageArchivesMaxBytes = 3100
	t.Cleanup(func() { usageArchivesMaxBytes = was })
	write := func(name string, size int, at time.Time) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), size), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	now := time.Now()
	// the rotation's new archive and four older ones, 1 KiB each: the new
	// one and the newest two old fit the cap
	made := write("usage-20261204-120000.jsonl", 1024, now)
	older := []string{
		write("usage-20261203-120000.jsonl", 1024, now.Add(-24*time.Hour)),
		write("usage-20261202-120000.jsonl", 1024, now.Add(-48*time.Hour)),
		write("usage-20261201-120000.jsonl", 1024, now.Add(-72*time.Hour)),
		write("usage-20261130-120000.jsonl", 1024, now.Add(-96*time.Hour)),
	}
	active := write("usage.jsonl", 512, now)
	other := write("usage-computer.json", 512, now)
	pruneRotatedLogs(filepath.Join(dir, "usage.jsonl"), made)
	for _, p := range []string{made, older[0], older[1], active, other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("a kept file was removed: %s (%v)", p, err)
		}
	}
	for _, p := range older[2:] {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("an archive beyond the cap was kept: %s (%v)", p, err)
		}
	}
}
