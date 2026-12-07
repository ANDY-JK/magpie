package plugin

// Plugin updates, as magpie keeps itself up to date: a little after magpie
// starts and every hour it looks for newer versions, and every one of them
// waits for the reader, who sees it on Plugins and starts it with a click
// (Update, Update all). Nothing is installed by itself: a release carries
// no signature, so a new version is the user's call. The one update that
// acts without the user is a built-in subscription's move needing the
// plugin's minimum version (keepMovedCurrent in internal/provider). A
// plugin pinned to a version stays on it. Before an update the installed
// version is kept as its rollback point. Updating never cuts a reply
// streaming through a plugin: the host it runs on finishes it (see
// Restart).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/ghtoken"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/internal/update"
)

// Updates is what magpie's last look at npm found for the plugins.
type Updates struct {
	Checked time.Time `json:"checked"`
	// Waiting are the plugins with a newer version, waiting for the reader:
	// every plugin's, the community's included. Nothing is installed by the
	// look.
	Waiting []Waiting `json:"waiting"`
	// Updated are the plugins magpie updated by itself, the latest last:
	// what a magpie from before updates waited for the reader wrote, kept
	// for the page's "updated automatically" note.
	Updated []Updated `json:"updated"`
	// Rollback is the version installed before each plugin's last update,
	// by package: the point an update that fails is put back to, and the
	// version Bun's install cache keeps for it.
	Rollback []Rollback `json:"rollback,omitempty"`
}

// Waiting is a plugin with a newer version on npm than the one installed,
// or, for one from a git repository (Git), whose repository is at another
// commit than the one installed: Version and Latest are then the two
// commits.
type Waiting struct {
	Spec    string `json:"spec"`
	Package string `json:"package"`
	Version string `json:"version"`
	Latest  string `json:"latest"`
	Git     bool   `json:"git,omitempty"`
}

// Updated is a plugin magpie updated by itself.
type Updated struct {
	Package string    `json:"package"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	At      time.Time `json:"at"`
}

// Rollback is a plugin's version before an update: What it was installed at
// (Version, or Commit for a git one) and the spec that was on the list. An
// update that fails puts it back.
type Rollback struct {
	Package string    `json:"package"`
	Spec    string    `json:"spec"`
	Version string    `json:"version,omitempty"`
	Commit  string    `json:"commit,omitempty"`
	At      time.Time `json:"at"`
}

const (
	// updateEvery is how often magpie looks for plugin updates: a fix to a
	// community plugin is on the page within the hour (one look at npm's
	// metadata for the plugins installed; six hours left someone told of a
	// fix installing it by hand, #681)
	updateEvery = time.Hour
	// bunEvery is how often magpie looks for a newer Bun
	bunEvery = 6 * time.Hour
	// keepUpdated is how many updates magpie remembers making
	keepUpdated = 20
)

// Pinned is whether spec names a version (or a range or a tag other than
// latest): the user chose it, and it stays. A git one's version is its
// repository's, not npm's: it is never pinned, and never asked of npm.
func Pinned(spec string) bool {
	if IsPath(spec) || IsGit(spec) {
		return false
	}
	v := strings.TrimPrefix(spec, Name(spec))
	return v != "" && v != "@latest"
}

var (
	updatesMu sync.Mutex
	// latestOf is the version npm has of each package, asked now, "" for
	// one it never told (tests stub it). Not Info's answer of up to an
	// hour ago: a magpie started after a community fix was published, or
	// the hourly look, found the version before it and updated nothing
	// for another hour (ysm119 on Discord: Cursor's 0.2.25 a quarter of an
	// hour after it was published, on a magpie started since).
	latestOf = func(ctx context.Context, names []string) map[string]string {
		out := map[string]string{}
		for n, i := range infoWithin(ctx, names, 0) {
			out[n] = i.Version
		}
		return out
	}
	// installVersion installs the version of the package given, as a
	// rollback does (installAt; tests stub it)
	installVersion = installAt
)

func updatesPath() string { return filepath.Join(settings.Dir(), "plugin-updates.json") }

func readUpdates() Updates {
	var u Updates
	if b, err := steady.ReadFile(updatesPath()); err == nil {
		_ = json.Unmarshal(b, &u)
	}
	return u
}

// writeUpdates writes b as plugin-updates.json. readUpdates reads a file
// that doesn't parse as no updates, and Updated, the plugins magpie updated
// by itself, can't be found again: such a file is kept aside first, and
// one that can't be isn't written over.
func writeUpdates(b []byte) error {
	if err := lastgood.KeepUnparsed(updatesPath(), lastgood.Into[Updates]); err != nil {
		return err
	}
	return writeWhole(updatesPath(), b)
}

// waitsNoMore is whether an update the last look found waits no more: the
// plugin was updated, removed or switched off since. A git one waits only
// while the commit installed is still the one the look saw installed and
// its repository's commit then is another: the repository may move on
// between the look and the reader's Update, which then installs a commit
// newer than the look's, and that kept the dot and Update all up till the
// next look, an hour later, Update only saying it was up to date
// (matrix0487, #4802: fdaa691 installed, 3b411a5 found, ba898e7 updated to).
func waitsNoMore(have map[string]Entry) func(Waiting) bool {
	return func(w Waiting) bool {
		e, ok := have[w.Package]
		if ok && w.Git {
			return e.Off || e.Spec != w.Spec || !GitBehind(e.Spec, w.Latest) || !SameCommit(GitCommit(e.Spec), w.Version)
		}
		return !ok || e.Off || !update.Newer(w.Latest, Installed(e.Spec))
	}
}

// installedNow is each plugin on the list by its package.
func installedNow() map[string]Entry {
	have := map[string]Entry{}
	for _, e := range Load().Plugins {
		have[Name(e.Spec)] = e
	}
	return have
}

// settleWaiting writes plugin-updates.json again without the updates that
// wait no more, after an install or update: what the reader has just
// updated isn't kept on file as waiting until the next look rewrites it.
func settleWaiting() {
	updatesMu.Lock()
	defer updatesMu.Unlock()
	u := readUpdates()
	n := len(u.Waiting)
	if n == 0 {
		return
	}
	if u.Waiting = slices.DeleteFunc(u.Waiting, waitsNoMore(installedNow())); len(u.Waiting) == n {
		return
	}
	if b, err := json.MarshalIndent(u, "", "  "); err == nil {
		if err := os.MkdirAll(settings.Dir(), 0o700); err == nil {
			_ = writeUpdates(b)
		}
	}
}

// PendingUpdates is what the last look found, less what has changed since:
// a plugin updated, removed or switched off since waits no more.
func PendingUpdates() Updates {
	updatesMu.Lock()
	defer updatesMu.Unlock()
	u := readUpdates()
	u.Waiting = slices.DeleteFunc(u.Waiting, waitsNoMore(installedNow()))
	if u.Waiting == nil {
		u.Waiting = []Waiting{}
	}
	if u.Updated == nil {
		u.Updated = []Updated{}
	}
	return u
}

// LastUpdated is the update magpie made by itself to the package since
// the time given, if it made one.
func LastUpdated(pkg string, since time.Time) (Updated, bool) {
	u := PendingUpdates()
	for i := len(u.Updated) - 1; i >= 0; i-- {
		if x := u.Updated[i]; x.Package == pkg && x.At.After(since) {
			return x, true
		}
	}
	return Updated{}, false
}

// keepRollback writes down e's installed version as its rollback point
// before an update replaces it: Version for an npm one, Commit for a git
// one, and the spec the list has so a failed update can install that spec
// again. Bun's install cache keeps the version too (pruneInstallCache
// reads this). A record that can't be written is logged and doesn't stop
// the update.
func keepRollback(e Entry) Rollback {
	r := Rollback{Package: Name(e.Spec), Spec: e.Spec, At: time.Now().UTC().Truncate(time.Second)}
	if IsGit(e.Spec) {
		r.Commit = GitCommit(e.Spec)
	} else {
		r.Version = Installed(e.Spec)
	}
	if r.Version == "" && r.Commit == "" {
		return r
	}
	updatesMu.Lock()
	defer updatesMu.Unlock()
	u := readUpdates()
	u.Rollback = slices.DeleteFunc(u.Rollback, func(x Rollback) bool { return x.Package == r.Package })
	u.Rollback = append(u.Rollback, r)
	if n := len(u.Rollback); n > keepUpdated {
		u.Rollback = u.Rollback[n-keepUpdated:]
	}
	b, err := json.MarshalIndent(u, "", "  ")
	if err != nil {
		return r
	}
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		return r
	}
	if err := writeUpdates(b); err != nil {
		log.Printf("plugin-updates.json: %s %s isn't kept as its rollback point: %s", r.Package, firstNonEmpty(r.Version, r.Commit), err)
	}
	return r
}

// restoreRollback puts back the version an update replaced when the update
// failed: the version installed again from the spec the list has, or the
// commit from before for a git one. One that never left is left alone.
func restoreRollback(ctx context.Context, r Rollback) {
	if r.Package == "" {
		return
	}
	if r.Commit != "" {
		if r.Spec != "" && SameCommit(GitCommit(r.Spec), r.Commit) {
			return
		}
		base, _, _ := strings.Cut(r.Spec, "#")
		if base == "" {
			return
		}
		if err := install(ctx, base+"#"+r.Commit); err != nil {
			log.Printf("putting %s back to %s after a failed update: %s", r.Package, r.Commit, err)
		}
		return
	}
	if r.Version == "" || Installed(r.Package) == r.Version {
		return
	}
	if err := installVersion(ctx, r.Package, r.Version); err != nil {
		log.Printf("putting %s back to %s after a failed update: %s", r.Package, r.Version, err)
	}
}

// rollbackVersions is the version kept as each package's rollback point,
// by package: what Bun's install cache must not prune.
func rollbackVersions() map[string]string {
	keep := map[string]string{}
	for _, r := range readUpdates().Rollback {
		if r.Version != "" {
			keep[r.Package] = r.Version
		}
	}
	return keep
}

// CheckUpdates asks npm (and each git repository) for every plugin's newest
// version and writes the newer ones down as waiting for the reader. Nothing
// is installed: a release carries no signature, so the reader starts the
// update (Update, Update all), while a moved built-in's minimum version is
// keepMovedCurrent's to install.
func CheckUpdates(ctx context.Context) (Updates, error) {
	var es, gits []Entry
	var names []string
	for _, e := range Load().Plugins {
		// a git one's package may be on npm too, as someone else's: its
		// repository is asked instead
		if IsGit(e.Spec) && !e.Off {
			gits = append(gits, e)
		} else if !IsPath(e.Spec) && !IsGit(e.Spec) {
			es = append(es, e)
			names = append(names, Name(e.Spec))
		}
	}
	latest := map[string]string{}
	if len(names) > 0 {
		latest = latestOf(ctx, names)
	}
	var waiting []Waiting
	// a git one waits like any other: its repository's newest commit is
	// nobody's release
	for _, e := range gits {
		if head, err := GitHead(ctx, e.Spec, true); err == nil && GitBehind(e.Spec, head) {
			waiting = append(waiting, Waiting{Spec: e.Spec, Package: Name(e.Spec), Version: short(GitCommit(e.Spec)), Latest: short(head), Git: true})
		}
	}
	for _, e := range es {
		pkg, have, now := Name(e.Spec), Installed(e.Spec), latest[Name(e.Spec)]
		if e.Off || have == "" || now == "" || !update.Newer(now, have) {
			continue
		}
		waiting = append(waiting, Waiting{Spec: e.Spec, Package: pkg, Version: have, Latest: now})
	}
	updatesMu.Lock()
	u := readUpdates()
	u.Checked = time.Now().UTC().Truncate(time.Second)
	u.Waiting = waiting
	if b, err := json.MarshalIndent(u, "", "  "); err == nil {
		if err := os.MkdirAll(settings.Dir(), 0o700); err == nil {
			_ = writeUpdates(b)
		}
	}
	updatesMu.Unlock()
	return u, nil
}

// InstallMissing installs again each plugin on the list whose package
// isn't in plugins/ (a git one's too when package.json no longer names
// it), and says how many it installed. A package with a rollback point is
// put back at that version (or commit), not at what its spec resolves to
// now: a missing package is repaired, never updated without the reader's
// click. Nothing else does this: an update skips a plugin with no version
// installed, and the host says "no such plugin" for it at every start until
// the user takes it off and adds it again (#2002, anganing: after an update
// every plugin switched on said so, on Windows). One switched off is
// installed too, so it loads when it is switched back on.
func InstallMissing(ctx context.Context) (int, error) {
	n := 0
	var errs []error
	rollback := map[string]Rollback{}
	for _, r := range readUpdates().Rollback {
		rollback[r.Package] = r
	}
	for _, e := range Load().Plugins {
		if IsPath(e.Spec) || Installed(e.Spec) != "" {
			continue
		}
		err := installMissingOne(ctx, e, rollback[Name(e.Spec)])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Spec, err))
			continue
		}
		if err := ensurePi(ctx, Target(e.Spec)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Spec, err))
		}
		n++
	}
	if n > 0 {
		settleWaiting()
		Restart()
	}
	return n, errors.Join(errs...)
}

// installMissingOne installs e again: at its rollback point when one was
// kept, else as its spec says. The rollback version is the one that was
// installed before the last update; an exact version bun won't install any
// more falls back to the spec, best effort.
func installMissingOne(ctx context.Context, e Entry, r Rollback) error {
	switch {
	case r.Commit != "":
		base, _, _ := strings.Cut(e.Spec, "#")
		return install(ctx, base+"#"+r.Commit)
	case r.Version != "":
		err := installVersion(ctx, Name(e.Spec), r.Version)
		if err == nil {
			return nil
		}
		log.Printf("%s %s isn't installed again; taking its spec: %s", Name(e.Spec), r.Version, err)
	}
	return install(ctx, e.Spec)
}

// KeepUpdated looks for plugin updates a little after magpie starts, then
// every updateEvery, and writes the newer versions down for the reader;
// it installs nothing. Run by the magpie serving the gateway (one magpie,
// never two at once).
func KeepUpdated(ctx context.Context) {
	t := time.NewTimer(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if len(Load().Plugins) > 0 {
			cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			if n, err := InstallMissing(cctx); n > 0 || err != nil {
				log.Printf("installed %d missing plugins again: %v", n, err)
			}
			_, _ = CheckUpdates(cctx)
			cancel()
		}
		t.Reset(updateEvery)
	}
}

// VersionCheck is what asking npm now found of one installed plugin.
type VersionCheck struct {
	Spec    string `json:"spec"`
	Package string `json:"package"`
	Version string `json:"version"`          // installed
	Latest  string `json:"latest,omitempty"` // npm's newest, when it answered
	// Status is "update" (npm has a newer version), "current", "unknown"
	// (npm didn't say: Why and Error say why), or "folder" for one that
	// has no versions to ask about. For a plugin from a git repository it
	// is its repository's answer: "update" when it is at another commit
	// than Commit (Head), "current", "unknown" (it didn't say), or "git"
	// when no commit can be compared (bun named none it installed).
	Status string `json:"status"`
	// Commit and Head are a git one's commit installed and its
	// repository's now, as the page shows them
	Commit string `json:"commit,omitempty"`
	Head   string `json:"head,omitempty"`
	// Why is why npm didn't say: "offline" (not reached), "limited" (too
	// many requests), "registry" (it answered with an error) or "missing"
	// (it has no such package)
	Why   string `json:"why,omitempty"`
	Error string `json:"error,omitempty"`
	// Limited is set when a git one's repository couldn't be asked
	// because GitHub's rate limit was used up, for the page to say so in
	// its own words, as the library's skills do (#1942)
	Limited *GitHubLimit `json:"limited,omitempty"`
	// Auto is whether magpie updates it by itself: false for every plugin,
	// as no release is signed and every update waits for the reader; kept
	// for the page's API
	Auto bool `json:"auto"`
	Off  bool `json:"off"`
}

// GitHubLimit is GitHub's rate limit used up: until when (RFC 3339, ""
// when GitHub didn't say), and whether the request carried a GitHub token.
type GitHubLimit struct {
	Until string `json:"until,omitempty"`
	Token bool   `json:"token,omitempty"`
}

// VersionChecks is what a check asked now found.
type VersionChecks struct {
	At      time.Time      `json:"at"`
	Plugins []VersionCheck `json:"plugins"`
}

// checkEach is how long npm is waited for, for each package a check asks
var checkEach = 15 * time.Second

// CheckNow asks npm now, not what it said within the hour, for the newest
// version of each installed plugin, for the reader's Check for updates.
// Nothing is installed: what it finds is updated as any update is, with
// Upgrade or Update all. What npm says is kept, as Info keeps it, and every
// update found (the community's included) waits for the reader as the
// background look's do, putting the dot on Plugins.
func CheckNow(ctx context.Context) VersionChecks {
	es := Load().Plugins
	out := make([]VersionCheck, len(es))
	var wg sync.WaitGroup
	sem := make(chan struct{}, npmAtOnce)
	for i, e := range es {
		c := VersionCheck{Spec: e.Spec, Package: Name(e.Spec), Version: Installed(e.Spec), Off: e.Off}
		// Auto is false for every plugin now: no release is signed, so
		// every update waits for the reader, the community's included
		switch {
		case IsPath(e.Spec):
			c.Status = "folder"
		case IsGit(e.Spec):
			if c.Commit = short(GitCommit(e.Spec)); c.Commit == "" {
				c.Status = "git"
			}
		}
		out[i] = c
		if c.Status != "" {
			continue
		}
		if IsGit(e.Spec) {
			wg.Add(1)
			go func(c *VersionCheck, spec string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				cctx, cancel := context.WithTimeout(ctx, checkEach)
				head, err := GitHead(cctx, spec, true)
				cancel()
				if err != nil {
					c.Status, c.Why, c.Error = "unknown", whyNot(err), err.Error()
					var l ghtoken.Limited
					if errors.As(err, &l) {
						c.Limited = &GitHubLimit{Token: l.Token}
						if !l.Until.IsZero() {
							c.Limited.Until = l.Until.UTC().Format(time.RFC3339)
						}
					}
					return
				}
				c.Head, c.Status = short(head), "current"
				if GitBehind(spec, head) {
					c.Status = "update"
				}
			}(&out[i], e.Spec)
			continue
		}
		wg.Add(1)
		go func(c *VersionCheck) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(ctx, checkEach)
			info, err := npmAsk(cctx, c.Package)
			cancel()
			if err == nil || errors.Is(err, errNotFound) {
				npmMu.Lock()
				npmCached()[c.Package] = npmEntry{info, time.Now()}
				saveNPM()
				npmMu.Unlock()
			}
			if err == nil && info.Version == "" {
				err = errors.New("npm named no version")
			}
			if err != nil {
				c.Status, c.Why, c.Error = "unknown", whyNot(err), err.Error()
				return
			}
			c.Latest, c.Status = info.Version, "current"
			if c.Version != "" && update.Newer(info.Version, c.Version) {
				c.Status = "update"
			}
		}(&out[i])
	}
	wg.Wait()
	now := time.Now().UTC().Truncate(time.Second)

	// every update found waits for the reader, the community's included;
	// one npm didn't answer for waits as it did
	updatesMu.Lock()
	u := readUpdates()
	asked := map[string]bool{}
	var waiting []Waiting
	for _, c := range out {
		if c.Status == "unknown" || c.Status == "git" || c.Status == "folder" {
			continue
		}
		asked[c.Package] = true
		switch {
		case c.Status != "update" || c.Off:
		case c.Head != "":
			waiting = append(waiting, Waiting{Spec: c.Spec, Package: c.Package, Version: c.Commit, Latest: c.Head, Git: true})
		default:
			waiting = append(waiting, Waiting{Spec: c.Spec, Package: c.Package, Version: c.Version, Latest: c.Latest})
		}
	}
	for _, w := range u.Waiting {
		if !asked[w.Package] {
			waiting = append(waiting, w)
		}
	}
	u.Checked, u.Waiting = now, waiting
	if b, err := json.MarshalIndent(u, "", "  "); err == nil {
		if err := os.MkdirAll(settings.Dir(), 0o700); err == nil {
			_ = writeUpdates(b)
		}
	}
	updatesMu.Unlock()
	return VersionChecks{At: now, Plugins: out}
}

// whyNot is why npm said nothing of a package, in a word the page says in
// its own: not reached, too many requests, an error, or no such package.
func whyNot(err error) string {
	var se *statusError
	var ue *url.Error
	var ne net.Error
	switch {
	case errors.Is(err, errNotFound):
		return "missing"
	case errors.As(err, &se) && se.Code == http.StatusTooManyRequests, errors.As(err, new(ghtoken.Limited)):
		return "limited"
	case errors.As(err, &se):
		return "registry"
	case errors.As(err, &ue), errors.As(err, &ne), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "offline"
	}
	return "registry"
}
