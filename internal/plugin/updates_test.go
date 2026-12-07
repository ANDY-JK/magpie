package plugin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// installedAt fakes the package installed at version v.
func installedAt(t *testing.T, pkg, v string) {
	t.Helper()
	dir := Target(pkg)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{"name": pkg, "version": v})
	if err := os.WriteFile(filepath.Join(dir, "package.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Every plugin's newer version waits for the reader, the community's
// included: the look installs nothing. One waits no more once updated, and
// one switched off is left alone.
func TestCheckUpdates(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	const (
		ours   = "@magpie-community/opencode-zed-auth"
		pinned = "@magpie-community/opencode-kiro-auth"
		theirs = "opencode-gemini-auth"
		off    = "@magpie-community/opencode-qoder-auth"
		fresh  = "@magpie-community/opencode-grok-auth"
	)
	if err := save(List{Plugins: []Entry{{Spec: ours + "@latest"}, {Spec: pinned + "@0.1.2"}, {Spec: theirs + "@latest"}, {Spec: off + "@latest", Off: true}, {Spec: fresh}}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{ours, pinned, theirs, off} {
		installedAt(t, p, "0.1.2")
	}
	installedAt(t, fresh, "0.2.0")
	latest := map[string]string{ours: "0.1.4", pinned: "0.1.4", theirs: "1.0.0", off: "0.1.4", fresh: "0.2.0"}
	was := latestOf
	t.Cleanup(func() { latestOf = was })
	latestOf = func(context.Context, []string) map[string]string { return latest }

	u, err := CheckUpdates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// the community's newer version is on the page, not installed
	if v := Installed(ours + "@latest"); v != "0.1.2" {
		t.Fatalf("the look installed %s, want it left at 0.1.2", v)
	}
	if len(u.Updated) != 0 {
		t.Fatalf("the look said it updated: %+v", u.Updated)
	}
	p := PendingUpdates()
	var waiting []string
	for _, w := range p.Waiting {
		waiting = append(waiting, w.Package+"@"+w.Latest)
	}
	if strings.Join(waiting, ",") != ours+"@0.1.4,"+pinned+"@0.1.4,"+theirs+"@1.0.0" {
		t.Fatalf("Waiting = %v", waiting)
	}
	if x, ok := LastUpdated(ours, time.Now().Add(-time.Hour)); ok {
		t.Fatalf("a look that installed nothing told an update: %+v", x)
	}

	// the reader updates theirs: it waits no more, before magpie looks again
	installedAt(t, theirs, "1.0.0")
	if p := PendingUpdates(); len(p.Waiting) != 2 || p.Waiting[0].Package != ours || p.Waiting[1].Package != pinned {
		t.Fatalf("after updating %s, Waiting = %+v", theirs, p.Waiting)
	}
	// looking again still installs nothing, and keeps the community's newer
	// one waiting for its reader
	if u, err := CheckUpdates(context.Background()); err != nil || len(u.Updated) != 0 || len(u.Waiting) != 2 {
		t.Fatalf("looking again: %+v, %v", u, err)
	}
	if v := Installed(ours + "@latest"); v != "0.1.2" {
		t.Fatalf("looking again installed %s", v)
	}
}

// An npm community plugin with a newer version: the look puts it on the
// page and installs nothing; Update all is what installs it, and the
// version it left is kept as the rollback point.
func TestCommunityUpdateWaitsForTheReader(t *testing.T) {
	sandbox(t)
	serveRegistry(t, nil)
	const pkg = "opencode-reader-auth"
	heldRegistry(t, pkg, map[string]time.Time{"1.0.0": time.Now().Add(-72 * time.Hour), "2.0.0": time.Now().Add(-48 * time.Hour)}, "2.0.0")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if _, err := Add(ctx, pkg+"@1.0.0"); err != nil {
		t.Fatal(err)
	}
	// as its row keeps it after the first install: npm's latest, unpinned
	if err := save(List{Plugins: []Entry{{Spec: pkg + "@latest"}}}); err != nil {
		t.Fatal(err)
	}

	u, err := CheckUpdates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v := Installed(pkg); v != "1.0.0" {
		t.Fatalf("the look installed %s, want it left at 1.0.0", v)
	}
	if len(u.Updated) != 0 || len(u.Waiting) != 1 || u.Waiting[0].Package != pkg || u.Waiting[0].Latest != "2.0.0" {
		t.Fatalf("the look: %+v, want %s 2.0.0 waiting", u, pkg)
	}

	if err := Update(ctx); err != nil {
		t.Fatal(err)
	}
	if v := Installed(pkg); v != "2.0.0" {
		t.Fatalf("Update all left %s at %s, want 2.0.0", pkg, v)
	}
	if w := PendingUpdates().Waiting; len(w) != 0 {
		t.Fatalf("still waiting after Update all: %+v", w)
	}
	if r := readUpdates().Rollback; len(r) != 1 || r[0].Package != pkg || r[0].Version != "1.0.0" || r[0].Spec != pkg+"@latest" {
		t.Fatalf("rollback points = %+v, want %s 1.0.0", r, pkg)
	}
}

func TestPinned(t *testing.T) {
	for spec, want := range map[string]bool{
		"@magpie-community/opencode-zed-auth":          false,
		"@magpie-community/opencode-zed-auth@latest":   false,
		"@magpie-community/opencode-zed-auth@0.1.2":    true,
		"@magpie-community/opencode-zed-auth@^0.1.0":   true,
		"opencode-gemini-auth@next":                    true,
		"opencode-gemini-auth":                         false,
		filepath.Join(os.TempDir(), "plugin/index.js"): false,
	} {
		if Pinned(spec) != want {
			t.Errorf("Pinned(%q) = %v, want %v", spec, !want, want)
		}
	}
}

// A reply streaming through a plugin when the plugins are loaded again
// (one updated) goes on to its end, while the next request goes to the
// host started anew.
func TestRestartFinishesTheReply(t *testing.T) {
	sandbox(t)
	release := make(chan struct{})
	srv := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		if r.URL.Query().Get("slow") != "" {
			<-release
		}
		io.WriteString(w, "data: last\n\n")
	}))
	defer srv.Close()
	// deferred after srv.Close, so it runs first: Close waits for the
	// slow reply's handler, which a failed check would leave held (#1808)
	let := sync.OnceFunc(func() { close(release) })
	defer let()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := APIKey(ctx, "fakeco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	fetch := func(q string) (*http.Response, error) {
		return Fetch(ctx, FetchRequest{Provider: "fakeco", Model: "fake-1", NPM: "@ai-sdk/openai-compatible",
			URL: srv.URL + "/v1/chat/completions" + q, Method: "POST", Body: []byte(`{}`)})
	}
	res, err := fetch("?slow=1")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	before := generation.Load()
	Restart()
	// the host the reply streams through is still answering it
	time.Sleep(3 * time.Second)
	next, err := fetch("")
	if err != nil {
		t.Fatalf("a request after the restart: %v", err)
	}
	b, _ := io.ReadAll(next.Body)
	next.Body.Close()
	if generation.Load() == before || !strings.Contains(string(b), "last") {
		t.Fatalf("after the restart: a new host %v, %q", generation.Load() != before, b)
	}
	let()
	b, err = io.ReadAll(res.Body)
	if err != nil || !strings.Contains(string(b), "data: last") {
		t.Fatalf("the reply streaming through the restart: %q, %v", b, err)
	}
}
