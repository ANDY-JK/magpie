package gateway

// The routing history: every request's route, once it is done, kept on
// disk so the Routing view can show and replay a day long gone — the trace
// holds only the last few, and only since the gateway started. A day is a
// file of its own, one route a line; a day that is over is gzipped, the
// routes being much alike. Kept historyDays days and historyBytes in all,
// the oldest days going first.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/internal/usage"
)

const (
	historyDays  = 30
	historyBytes = 200 << 20
	historyMax   = 2000 // the routes of one day served at most: its latest
)

// HistoryDir is where the days are kept: ~/.config/magpie/routing.
func HistoryDir() string { return filepath.Join(filepath.Dir(provider.Path()), "routing") }

// keepRoutes is whether done routes are written to disk. Off in the
// package's tests: a write still going when a test ends would put the
// routing directory back into its temporary HOME as that is removed.
var keepRoutes = true

// testSandbox is testenv.Marker, which gateway can't import outside its
// tests: set in a test binary testenv isolated.
const testSandbox = "MAGPIE_TEST_SANDBOX"

// keepsRoutes says whether a done route is written to disk: never in a test
// binary testenv isolated. The write runs behind the request that ended the
// route, so one still going when its test ended put routing/ back into the
// test's config folder as that was removed, failing its TempDir cleanup
// with "directory not empty": internal/gui's TestContextTextAPI (#1543),
// and any package whose tests send a request through a gateway (gui, tui,
// agent, davsync). No test outside this package reads the history back.
func keepsRoutes() bool { return keepRoutes && os.Getenv(testSandbox) == "" }

// history separates the lock a reader needs from the IO a writer does.
// history.mu still guards the counted/tally caches and every read of the day
// files; the write path takes historyWrite instead, so a save's
// MkdirAll/open/write/close and a prune's gzip never hold up History,
// DayTallies or HistoryRoute (#F-14). historyWrite also serializes the
// writers, keeping a day's lines in append order and gzip's read/modify of a
// day whole.
var history struct {
	mu     sync.Mutex
	counts map[string]counted // a day's file → its requests, as of its size
	// the live page's tallies of today (DayTallies): each file's bytes
	// folded in so far, up to the end of its last whole line, so a look
	// reads only what was added since (#3383: a busy day is 350 MB)
	talliedDay string
	talliedOff map[string]int64
	tallies    map[tallyID]*Tally
}

// historyFold serializes DayTallies' folds: each one takes history.mu only
// to snapshot the day's state and to put the folded copy back, so a busy
// day's hundreds of MB are folded without holding up History or the next
// look's snapshot (#perf-2). history.mu is not taken for the read itself.
var historyFold sync.Mutex

// historyWrite serializes the writers only: a slow disk or a day's gzip
// blocks other saves, never a reader of the history. pruned is the last
// prune's time, read and written only under this lock.
var historyWrite struct {
	mu     sync.Mutex
	pruned time.Time
}

type counted struct {
	size int64
	n    int
	// a day's .jsonl, still written to: the bytes tallied, up to the end
	// of its last whole line, and where each of its lines starts, so a
	// look reads only what was added since and parses only the latest
	// lines (#3383: a busy day's file is 350 MB and was read whole at every
	// look, every 15s while the Routing view was open)
	off    int64
	starts []int64
}

const dayForm = "2006-01-02"

// historyClock is the time saveRoute prunes the days by: which day is today,
// and which are over or too old. A variable for the tests.
var historyClock = time.Now

// saveRoute adds a done route to its day. Errors are swallowed: keeping
// the history must never break a call. The line is written through keptLine,
// which drops the candidate fields the history's readers never use (F-15);
// an older, full-keyed line still reads back the same. Only the append and
// the prune are serialized, on historyWrite: the reader's history.mu is not
// taken here, so a slow disk or a day's gzip can't hold up History,
// DayTallies or HistoryRoute. The line is marshalled before the lock, on the
// caller's goroutine.
func saveRoute(r Route) {
	r.Seq = 0
	b, err := keptLine(r)
	if err != nil {
		return
	}
	historyWrite.mu.Lock()
	defer historyWrite.mu.Unlock()
	dir := HistoryDir()
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, r.Time.Local().Format(dayForm)+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	f.Write(append(b, '\n'))
	f.Close()
	if now := historyClock(); now.Sub(historyWrite.pruned) > time.Hour {
		historyWrite.pruned = now
		pruneHistory(dir, now)
	}
}

// pruneHistory gzips the days that are over, and drops the days older than
// historyDays, then the oldest until what is left fits historyBytes. A day
// goes whole, as it does once its late routes are in its .gz: a late route's
// file left beside the .gz (gzipFile) goes with it. A file that can't be
// removed stays.
func pruneHistory(dir string, now time.Time) {
	// a .gz.tmp left by a magpie stopped before renaming it (gzipFile) goes
	// once it is an hour old: a younger one may be another magpie's, still
	// being written
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if !strings.HasSuffix(e.Name(), ".jsonl.gz.tmp") {
			continue
		}
		if fi, err := e.Info(); err == nil && now.Sub(fi.ModTime()) > time.Hour {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	today := now.Local().Format(dayForm)
	for _, d := range historyFiles(dir) {
		if d.day < today && !strings.HasSuffix(d.path, ".gz") {
			gzipFile(d.path)
		}
	}
	oldest := now.Local().AddDate(0, 0, -historyDays+1).Format(dayForm)
	days := historyFiles(dir)
	var total int64
	for _, d := range days {
		total += d.size
	}
	drop := ""               // the day being dropped, whole: historyFiles puts its files next to each other
	for _, d := range days { // oldest first
		if d.day != drop && (d.day >= oldest && total <= historyBytes || d.day == today) {
			continue
		}
		drop = d.day
		if os.Remove(d.path) == nil {
			total -= d.size
		}
	}
}

// gzipFile gzips a day's file into its .gz. A day gzipped already keeps its
// .gz, the file's routes going after its own as a gzip member of their own
// (read back as one stream): a route that began before midnight and was done
// after the first prune past it is written to its day's file again. A route
// in the .gz already, from a file added and left behind (magpie stopped
// before removing it), isn't added again. A .gz cut short, or ending in a
// route cut short (an older magpie stopped, or the disk filled, as it or its
// file was written), is written anew from its whole routes and the file's
// when the file has a route to add: after the break the file's routes
// couldn't be read, and after a route cut short the first of them would join
// it. A last route whole but for its newline is kept. The .gz is read a route
// at a time, never held whole unzipped; it is replaced whole, never seen half
// written, and the file goes once its routes are in. The .gz is copied or
// rewritten and the file's new routes appended as a stream, file to
// gzip.Writer to a temp file, so neither a day's file nor its compressed
// result is ever held whole in memory (#F-14). A .gz that can't be read from
// disk is left as it is, and the file with it, for a later prune.
func gzipFile(path string) {
	gzPath := path + ".gz"

	// The .gz already there, if any: whether it reads whole (routes may go
	// after it) and which of the file's routes it already has. Opening it
	// first means the dedup set is built only when there is a .gz to dedup
	// against: on a day's first gzip there is none, and the file is the whole
	// day (a busy one 350 MB), so no set of its lines is held. A .gz that
	// can't be read is left for a later prune.
	haveOld := false
	if old, err := os.Open(gzPath); err == nil {
		haveOld = true
		old.Close()
	} else if !os.IsNotExist(err) {
		return
	}

	in := map[string]bool{} // the file's routes, each true once the .gz is seen to have it
	fileHasLine := false
	file, err := os.Open(path)
	if err != nil {
		return
	}
	forEachLine(file, func(l []byte) {
		if len(l) > 0 {
			fileHasLine = true
			if haveOld {
				in[string(l)] = false
			}
		}
	})
	file.Close()
	whole := true // the .gz, if there is one, can have routes go after it
	if haveOld {
		old, err := os.Open(gzPath)
		if err != nil {
			return
		}
		whole = gzRoutes(old, func(l []byte) {
			if _, ok := in[string(l)]; ok {
				in[string(l)] = true
			}
		})
		old.Close()
	}
	// added is whether a file route isn't in the .gz (or, with no .gz,
	// whether the file has a route). Only then is a new .gz written. A route
	// in the .gz cut short is not a whole route and so can't satisfy a file
	// line.
	added := false
	if !haveOld {
		added = fileHasLine
	} else {
		for _, ok := range in {
			if !ok {
				added = true
				break
			}
		}
	}
	if !added {
		os.Remove(path) // its routes are in the .gz already
		return
	}

	// Stream the merge into a temp file: whole .gz bytes copied as a first
	// member, or its whole routes rewritten when it was cut short, then the
	// file's new routes appended as one more gzip member (read back as one
	// stream). Each path's handle is opened per pass and closed before the
	// rename and the remove, since Windows won't replace or delete a file
	// another handle still holds open (#F-14).
	tmp := gzPath + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	fail := func() { out.Close(); os.Remove(tmp) }
	if whole && haveOld {
		old, err := os.Open(gzPath)
		if err != nil {
			fail()
			return
		}
		_, err = io.Copy(out, old)
		old.Close()
		if err != nil {
			fail()
			return
		}
	}
	z := gzip.NewWriter(out)
	nl := []byte{'\n'}
	add := func(l []byte) { z.Write(l); z.Write(nl) }
	if !whole && haveOld {
		old, err := os.Open(gzPath)
		if err != nil {
			fail()
			return
		}
		gzRoutes(old, add) // written anew, its whole routes first
		old.Close()
	}
	file, err = os.Open(path)
	if err != nil {
		fail()
		return
	}
	forEachLine(file, func(l []byte) {
		if len(l) > 0 && !in[string(l)] {
			add(l)
		}
	})
	file.Close()
	if z.Close() != nil || out.Close() != nil || steady.Rename(tmp, gzPath) != nil {
		fail()
		return
	}
	os.Remove(path)
}

// forEachLine calls f with each line of an open file, trimmed, from its
// current position. A last route whole but for its newline is a line too.
func forEachLine(f *os.File, fn func([]byte)) {
	br := bufio.NewReader(f)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			fn(bytes.TrimSpace(line))
		}
		if err != nil {
			return
		}
	}
}

// gzRoutes calls f with each route of a day's .gz in turn, a last route
// whole but for its newline among them and one cut short left out. It says
// whether the .gz read to its end, its last route ending in a newline: what
// a gzip member added after it needs to be read.
func gzRoutes(r io.Reader, f func([]byte)) bool {
	z, err := gzip.NewReader(r)
	if err != nil {
		return false
	}
	defer z.Close()
	br := bufio.NewReader(z)
	for {
		line, err := br.ReadBytes('\n')
		l := bytes.TrimSpace(line)
		if err != nil {
			if len(l) > 0 && json.Valid(l) {
				f(l)
			}
			return err == io.EOF && len(l) == 0
		}
		if len(l) > 0 {
			f(l)
		}
	}
}

type dayFile struct {
	day, path string
	size      int64
}

// historyFiles are the kept days, oldest first.
func historyFiles(dir string) []dayFile {
	es, _ := os.ReadDir(dir)
	var out []dayFile
	for _, e := range es {
		name := e.Name()
		day, _, _ := strings.Cut(name, ".")
		if _, err := time.Parse(dayForm, day); err != nil || !(strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".jsonl.gz")) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, dayFile{day, filepath.Join(dir, name), info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].day < out[j].day })
	return out
}

// HistoryDay is a kept day, and how many requests it had.
type HistoryDay struct {
	Day      string `json:"day"`
	Requests int    `json:"requests"`
}

// History is the days kept, newest first, and the routes of day, oldest
// first — its latest historyMax, and whether there were more.
func History(day string) (days []HistoryDay, routes []Route, cut bool) {
	history.mu.Lock()
	defer history.mu.Unlock()
	routes = []Route{}
	if history.counts == nil {
		history.counts = map[string]counted{}
	}
	total := 0
	for _, d := range historyFiles(HistoryDir()) {
		// a .gz is read only when it is the one asked for, or it has
		// changed since it was counted: thirty days gzipped are not read
		// again at every look; a .jsonl only past what was tallied
		c, ok := history.counts[d.path]
		if !strings.HasSuffix(d.path, ".gz") {
			c = tally(d, c)
			if d.day == day {
				// the lines before the latest historyMax aren't parsed: a
				// route is written as it is done, so the file is nearly in
				// time order, and historySlack more cover one done late
				from := int64(0)
				if k := len(c.starts) - historyMax - historySlack; k > 0 {
					from = c.starts[k]
				}
				readDayFrom(d.path, from, func(line []byte) bool {
					routes = appendRoute(routes, line)
					return true
				})
			}
		} else if d.day == day || !ok || c.size != d.size {
			if d.day == day && (!ok || c.size != d.size) {
				// counted first, routes left as lines: a busy day's every
				// route parsed at once, to keep its latest historyMax, was
				// hundreds of MB, and a small server running the Context
				// tab went down (Yayoi_no_yume on X)
				n := 0
				readDay(d.path, func([]byte) bool { n++; return true })
				c, ok = counted{size: d.size, n: n}, true
			}
			n, skip := 0, -1
			if d.day == day && ok && c.size == d.size {
				skip = c.n - historyMax - historySlack
			}
			readDay(d.path, func(line []byte) bool {
				if n++; d.day == day && n > skip {
					routes = appendRoute(routes, line)
				}
				return true
			})
			c = counted{size: d.size, n: n}
		}
		history.counts[d.path] = c
		if d.day == day {
			total += c.n
		}
		if n := c.n; n > 0 {
			if len(days) > 0 && days[0].Day == d.day {
				days[0].Requests += n // a late route's file beside the day's .gz
			} else {
				days = append([]HistoryDay{{d.day, n}}, days...)
			}
		}
	}
	sort.SliceStable(routes, func(i, j int) bool { return routes[i].Time.Before(routes[j].Time) })
	if len(routes) > historyMax {
		routes = routes[len(routes)-historyMax:]
	}
	return days, routes, cut || total > historyMax
}

// historySlack: the lines read past a day's latest historyMax, for a
// route done after the later ones began.
const historySlack = 200

// historyParsed counts the routes History has parsed, for the tests.
var historyParsed atomic.Int64

func appendRoute(routes []Route, line []byte) []Route {
	historyParsed.Add(1)
	var r Route
	if json.Unmarshal(line, &r) != nil {
		return routes
	}
	r.routedAgain()
	r.Prompt.skillsApart()
	return append(routes, r)
}

// tally counts a day's .jsonl past what c has tallied: only its whole
// lines, a last one without its newline yet maybe half written. A file
// smaller than what was tallied was written over, and is counted again
// from its start.
func tally(d dayFile, c counted) counted {
	if d.size < c.off || c.size > d.size {
		c = counted{}
	}
	if d.size == c.size {
		return c
	}
	f, err := os.Open(d.path)
	if err != nil {
		return counted{size: d.size}
	}
	defer f.Close()
	if _, err := f.Seek(c.off, io.SeekStart); err != nil {
		return counted{size: d.size}
	}
	buf := make([]byte, 256<<10)
	at, start, full := c.off, c.off, false
	tail := false
	for {
		k, err := f.Read(buf)
		for i, b := range buf[:k] {
			switch b {
			case '\n':
				if full {
					c.starts = append(c.starts, start)
				}
				start, full = at+int64(i)+1, false
				c.off = start
			case ' ', '\t', '\r':
			default:
				full = true
			}
		}
		at += int64(k)
		if err != nil {
			tail = full
			break
		}
	}
	c.size, c.n = d.size, len(c.starts)
	if tail {
		c.n++ // counted as a line, as readDay reads it, but tallied again
	}
	return c
}

// routedAgain reads a route kept before Routed was: a try that asked
// another magpie's routing group was marked swapped for the member it
// routed to, and is routed (usage.GroupRouted). A try kept marked swapped
// for its model spelled with other separators (deepseek-v4.1-flash
// answered as deepseek-v4-1-flash) wasn't swapped (usage.SameSpelled), nor
// was one answered under Google's name for the deployment serving its
// Gemini model (gemini-3.8-flash as gemini-3.8-flash-n) or xAI's for a Grok
// one (grok-4.7 as grok-4.7-build), usage.ServingName, nor one answered
// under the name its provider's list gives it (usage.ListedAs). Its
// agent is named again as usage.AgentOf names it now, as the ledger's
// records are: Kimi Code's "kimi-code-cli", kept before AgentOf knew it,
// is Kimi Code ("kimi") on the Routing page and the Context tab too, its
// icon and name with it, not a card of its own drawn as the cube (jiabubu).
func (r *Route) routedAgain() {
	if r.Agent != "" {
		r.Agent = usage.AgentOf(r.Agent)
	}
	for i := range r.Tries {
		if tr := &r.Tries[i]; tr.Swapped && usage.GroupRouted(tr.Model, tr.Served) {
			tr.Swapped, tr.Routed = false, true
		} else if tr.Swapped && (usage.SameSpelled(tr.Model, tr.Served) || usage.ServingName(tr.Model, tr.Served) || usage.VendorAlias(tr.Model, tr.Served) || usage.RegionTail(tr.Model, tr.Served) || usage.ListedAs(tr.ID, tr.Model, tr.Served)) {
			tr.Swapped = false
		}
	}
	if n := len(r.Tries); n > 0 && r.Swapped && !r.Tries[n-1].Swapped && !r.Tries[n-1].Routed && r.Served == r.Tries[n-1].Served {
		r.Swapped = false
	}
	if n := len(r.Tries); n > 0 && r.Swapped && r.Tries[n-1].Routed && r.Served == r.Tries[n-1].Served {
		r.Swapped, r.Routed = false, true
	}
}

// readDay calls f with each line of a day's file.
func readDay(path string, f func([]byte) bool) { readDayFrom(path, 0, f) }

// readDayFrom calls f with each line of a day's file from byte off of a
// .jsonl, a line's start.
func readDayFrom(path string, off int64, f func([]byte) bool) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	if off > 0 {
		if _, err := file.Seek(off, io.SeekStart); err != nil {
			return
		}
	}
	var r io.Reader = file
	if strings.HasSuffix(path, ".gz") {
		z, err := gzip.NewReader(file)
		if err != nil {
			return
		}
		defer z.Close()
		r = z
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 {
			if !f(line) {
				return
			}
		}
	}
}

// Tally is one account or key's day, as the day's history tells it: how
// often it was tried, answered and failed, its latest answer, the models
// that answered, and how its latest try left it. The Routing page's
// accounts and keys say these of a whole day (#3351), read from the
// same files the Usage page reads, where counting the trace would say
// only of the last few requests the gateway keeps. What the history
// cannot say — the readings its latest request was weighed by, one model
// resting alone — the page keeps from the trace.
type Tally struct {
	ID       string         `json:"id"` // what rests after a failure, as Weighed has it
	Provider string         `json:"provider"`
	Name     string         `json:"name,omitempty"`
	Icon     string         `json:"icon,omitempty"`
	Preset   string         `json:"preset,omitempty"`
	Who      string         `json:"who,omitempty"`
	Kind     string         `json:"kind"`
	Agent    string         `json:"agent,omitempty"`
	Plan     string         `json:"plan,omitempty"`
	Model    string         `json:"model,omitempty"`
	Routing  string         `json:"routing,omitempty"`
	Rank     int            `json:"rank,omitempty"`
	Tried    int            `json:"tried"`
	OK       int            `json:"ok"`
	Fails    map[string]int `json:"fails,omitempty"`
	Last     int64          `json:"last,omitempty"`   // ms, of its latest answer
	AuthAt   int64          `json:"authAt,omitempty"` // ms, of its latest try refused for its sign-in (failAuth)
	Models   []string       `json:"models,omitempty"`
	Rest     *Rest          `json:"rest,omitempty"`   // how its latest try left it
	RestAt   int64          `json:"restAt,omitempty"` // ms, of when it did
	seen     int64          // ms, of the latest request that weighed it
}

// tallied is the part of a kept route the tallies and the availability
// fold read: one decode serves both, and json.Unmarshal leaves the rest of
// the line alone (#perf-2).
type tallied struct {
	Time       time.Time        `json:"time"`
	Turn       *bool            `json:"turn"`
	Kind       string           `json:"kind"`
	Sub        string           `json:"sub"`
	SubagentID string           `json:"subagentId"`
	Done       bool             `json:"done"`
	Order      []talliedWeighed `json:"order"`
	Tries      []Try            `json:"tries"`
}

// talliedWeighed is the part of a Weighed the day's tally reads. A kept
// line still carries the routing's whole weighing, which the page reads;
// the fold decodes only what it counts, so a line's tens of accounts don't
// allocate every field of a Weighed (#perf-2).
type talliedWeighed struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Icon     string `json:"icon,omitempty"`
	Preset   string `json:"preset,omitempty"`
	Who      string `json:"who,omitempty"`
	Kind     string `json:"kind"`
	Agent    string `json:"agent,omitempty"`
	Plan     string `json:"plan,omitempty"`
	Model    string `json:"model"`
	Routing  string `json:"routing"`
	Rank     int    `json:"rank,omitempty"`
	Rest     *Rest  `json:"rest,omitempty"`
}

// tallyID is what the page groups an account by: its provider and its
// user, however it is weighed into a request (its sign-in may move); a key
// or a provider by its own id. A struct, not a string, so a line's hundreds
// of weighed accounts make no key string each (#perf-2); the page's map key
// is built once per tally, when the day is handed out.
type tallyID struct {
	provider string
	who      string
	id       string
	account  bool
}

func tallyKey(w talliedWeighed) tallyID {
	if w.Kind == "account" && w.Who != "" {
		return tallyID{provider: w.Provider, who: strings.ToLower(strings.TrimSpace(w.Who)), account: true}
	}
	return tallyID{id: w.ID}
}

// key is the map key the Routing page reads its tallies by: the JSON array
// [provider, user] for an account, its id for a key or provider (as the
// page's keyOf reads it), built once per tally rather than per weighing.
func (k tallyID) key() string {
	if !k.account {
		return k.id
	}
	b, _ := json.Marshal([]string{k.provider, k.who})
	return string(b)
}

// Availability is how the last day's turns ended: recovered when a member
// failed and another answered in the same turn, lost when no member could.
// It is the Doctor's answer to "would a running agent's task have been cut
// short by a vendor or model glitch?" and folds in the same pass as
// DayTallies — no extra read of a busy day's hundreds of MB (#3383).
type Availability struct {
	Day       string         `json:"day"`
	Turns     int            `json:"turns"`
	Recovered int            `json:"recovered"`
	Lost      int            `json:"lost"`
	Causes    map[string]int `json:"causes,omitempty"`
}

// availability is today's folded counts; the offsets share DayTallies', so
// one file's bytes are read once for both.
var availability struct {
	day string
	off map[string]int64
	v   Availability
}

// foldAvailability counts one kept route into a: a try that failed before
// the turn's last, followed by a success, is a turn magpie saved. Only a
// route the turn marker names is a turn: the calls an agent makes on the
// side (a title, a prediction) and Claude Code's subagents are not; an
// older line, written before the marker, is read by its kind and subagent
// instead. A turn with a canceled try is the agent's to end, not a loss,
// and no cause of one.
func foldAvailability(a *Availability, r *tallied) {
	if r.Turn != nil {
		if !*r.Turn {
			return
		}
	} else if r.Kind != "" || r.Sub != "" || r.SubagentID != "" {
		return
	}
	a.Turns++
	failed, canceled := 0, false
	for _, tr := range r.Tries {
		if !tr.Done {
			continue
		}
		if tr.Fail == failCanceled {
			// the agent went away: the turn wasn't cut short by a vendor
			canceled = true
			continue
		}
		if tr.Status < 400 && tr.Fail == "" {
			if failed > 0 {
				a.Recovered++ // a member failed, another answered in this turn
			}
			return
		}
		failed++
	}
	if failed > 0 && !canceled {
		a.Lost++ // no member answered
		last := r.Tries[len(r.Tries)-1].Fail
		if last != "" {
			if a.Causes == nil {
				a.Causes = map[string]int{}
			}
			a.Causes[last]++
		}
	}
}

// DayTallies counts today's history per account or key, the Usage page's
// own source. The counts ride on the history read the live page already
// asks for, every 15s while it is open, so each look folds in only the
// lines added to today's files since the last: a busy day's file is
// hundreds of MB (#3383), read whole once at most. What it returns is a
// copy, written out after the lock is let go.
func DayTallies() map[string]Tally {
	day := historyClock().Local().Format(dayForm)
	// One fold at a time: a second look waits here, not on history.mu, so
	// History and a look's own snapshot aren't held up by the day's read.
	historyFold.Lock()
	defer historyFold.Unlock()

	// A short look at the state: the fold itself works on a private copy
	// of it, outside the lock the readers share (#perf-2).
	history.mu.Lock()
	var files []dayFile
	for _, d := range historyFiles(HistoryDir()) {
		if d.day == day {
			files = append(files, d)
		}
	}
	reset := history.talliedDay != day || history.tallies == nil ||
		availability.day != day || availability.off == nil
	have := map[string]bool{}
	for _, d := range files {
		have[d.path] = true
		// a file that shrank, or a .gz of today (a late route's day over
		// once), is counted again from the start: everything of the day
		if off, ok := history.talliedOff[d.path]; ok && (d.size < off || strings.HasSuffix(d.path, ".gz") && d.size != off) {
			reset = true
		}
		if off, ok := availability.off[d.path]; ok && (d.size < off || strings.HasSuffix(d.path, ".gz") && d.size != off) {
			reset = true
		}
	}
	for path := range history.talliedOff {
		if !have[path] { // a file gone, or the folder moved (a test's HOME)
			reset = true
		}
	}
	var offs, avOff map[string]int64
	var tallies map[tallyID]*Tally
	var av Availability
	if reset {
		offs, avOff = map[string]int64{}, map[string]int64{}
		tallies, av = map[tallyID]*Tally{}, Availability{Day: day}
	} else {
		offs, avOff = maps.Clone(history.talliedOff), maps.Clone(availability.off)
		tallies = make(map[tallyID]*Tally, len(history.tallies))
		for k, a := range history.tallies {
			c := *a
			c.Fails, c.Models = maps.Clone(a.Fails), slices.Clone(a.Models)
			if a.Rest != nil {
				rest := *a.Rest
				c.Rest = &rest
			}
			tallies[k] = &c
		}
		av = availability.v
		av.Causes = maps.Clone(av.Causes)
	}
	history.mu.Unlock()

	for _, d := range files {
		off := offs[d.path]
		if strings.HasSuffix(d.path, ".gz") {
			if off == d.size {
				continue
			}
			readDay(d.path, func(line []byte) bool {
				foldLine(tallies, &av, line)
				return true
			})
			offs[d.path], avOff[d.path] = d.size, d.size
			continue
		}
		if off < d.size {
			offs[d.path] = foldTalliesBoth(d.path, off, tallies, &av)
			avOff[d.path] = offs[d.path]
		}
	}

	out := make(map[string]Tally, len(tallies))
	for k, a := range tallies {
		c := *a
		c.Fails, c.Models = maps.Clone(a.Fails), slices.Clone(a.Models)
		out[k.key()] = c
	}

	// One short lock: the folded copy replaces the day's state.
	history.mu.Lock()
	history.talliedDay, history.talliedOff, history.tallies = day, offs, tallies
	availability.day, availability.off, availability.v = day, avOff, av
	history.mu.Unlock()
	return out
}

// AvailabilityOf is today's availability fold. The Doctor reads it after
// DayTallies, which has already folded the day's new lines into it.
func AvailabilityOf() Availability {
	DayTallies()
	history.mu.Lock()
	defer history.mu.Unlock()
	a := availability.v
	a.Causes = maps.Clone(a.Causes)
	return a
}

// foldTallies folds path's whole lines from off into tallies, and says
// where the first line not folded starts: a line still being written
// (another magpie's, say) waits for the next look.
func foldTallies(path string, off int64, tallies map[tallyID]*Tally) int64 {
	return foldTalliesBoth(path, off, tallies, nil)
}

// foldTalliesBoth is foldTallies and, in the same read, the Doctor's
// availability fold. One file's new bytes are read once for both.
func foldTalliesBoth(path string, off int64, tallies map[tallyID]*Tally, av *Availability) int64 {
	f, err := os.Open(path)
	if err != nil {
		return off
	}
	defer f.Close()
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return off
	}
	br := bufio.NewReaderSize(f, 256<<10)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil { // no newline yet: not a whole line
			return off
		}
		off += int64(len(line))
		if line = bytes.TrimSpace(line); len(line) > 0 {
			foldLine(tallies, av, line)
		}
	}
}

// foldLine decodes one kept line once — the tallies and the availability
// fold read the same fields — and folds it into both. A line that isn't
// JSON is counted as read, and folds nothing, as before.
func foldLine(tallies map[tallyID]*Tally, av *Availability, line []byte) {
	tallyLines.Add(1)
	var r tallied
	if json.Unmarshal(line, &r) != nil {
		return
	}
	foldTally(tallies, &r)
	if av != nil {
		foldAvailability(av, &r)
	}
}

// tallyLines counts the lines foldLine has read, for the tests.
var tallyLines atomic.Int64

// foldTally counts one kept route into tallies. A route is written as it
// is done, so a day's lines are nearly, not quite, in time order: which
// rest and which name are the latest is told by their times.
func foldTally(tallies map[tallyID]*Tally, r *tallied) {
	ms := r.Time.UnixMilli()
	var by map[string]*Tally                  // a try's seat → its tally
	if len(r.Order) > 0 && len(r.Tries) > 0 { // a line with neither has none to place
		by = make(map[string]*Tally, len(r.Order))
	}
	for _, w := range r.Order {
		k := tallyKey(w)
		a := tallies[k]
		if a == nil {
			a = &Tally{}
			tallies[k] = a
		}
		if a.seen == 0 || ms >= a.seen { // how the latest request weighed it
			a.ID, a.Provider, a.Name, a.Icon, a.Preset = w.ID, w.Provider, w.Name, w.Icon, w.Preset
			a.Who, a.Kind, a.Agent, a.Plan, a.Model, a.Routing, a.Rank = w.Who, w.Kind, w.Agent, w.Plan, w.Model, w.Routing, w.Rank
			a.seen = ms
		}
		// a rest on one model alone says nothing of the account (#1960),
		// which answers its others; the page keeps that one from the trace
		if w.Rest != nil && w.Rest.Model == "" && ms >= a.RestAt {
			rest := *w.Rest
			a.Rest, a.RestAt = &rest, ms
		}
		if by != nil {
			by[w.ID] = a
		}
	}
	for _, tr := range r.Tries {
		a := by[tr.ID]
		if a == nil || !tr.Done || tr.Fail == "canceled" { // the agent's doing, not its
			continue
		}
		end := tr.Start.UnixMilli() + tr.Millis
		a.Tried++
		if tr.Status < 400 && tr.Fail == "" {
			a.OK++
			a.Last = max(a.Last, end)
			m := tr.Model
			if m == "" {
				for _, w := range r.Order {
					if w.ID == tr.ID {
						m = w.Model
						break
					}
				}
			}
			if m != "" && !slices.Contains(a.Models, m) {
				a.Models = append(a.Models, m)
			}
		} else {
			f := tr.Fail
			if f == "" {
				f = "other"
			}
			if a.Fails == nil {
				a.Fails = map[string]int{}
			}
			a.Fails[f]++
			if f == failAuth {
				a.AuthAt = max(a.AuthAt, end)
			}
		}
		if tr.Rest != nil && tr.Rest.Model == "" && end >= a.RestAt {
			rest := *tr.Rest
			a.Rest, a.RestAt = &rest, end
		}
	}
}

// HistoryRoute searches the request's day and its neighbours (the browser and
// gateway may use different time zones), without holding up history writes.
func HistoryRoute(id int64, day time.Time) (Route, bool) {
	needle := []byte(`"id":` + strconv.FormatInt(id, 10) + `,`)
	for _, offset := range []int{0, -1, 1} {
		name := filepath.Join(HistoryDir(), day.AddDate(0, 0, offset).Format(dayForm)+".jsonl")
		for _, path := range []string{name, name + ".gz"} {
			var found Route
			readDay(path, func(line []byte) bool {
				if !bytes.Contains(line, needle) {
					return true
				}
				if json.Unmarshal(line, &found) != nil || found.ID != id {
					found = Route{}
					return true
				}
				found.routedAgain()
				found.Prompt.skillsApart()
				return false
			})
			if found.ID != 0 {
				return found, true
			}
		}
	}
	return Route{}, false
}
