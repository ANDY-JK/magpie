package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A package that went missing (a half-finished update, a removed folder) is
// repaired at its rollback point, not at what `@latest` resolves to now: a
// repair is not an update the reader didn't ask for.
func TestInstallMissingUsesRollbackVersion(t *testing.T) {
	dir := offSandbox(t)
	const pkg = "@magpie-community/opencode-keeper-auth"
	if err := save(List{Plugins: []Entry{{Spec: pkg + "@latest"}}}); err != nil {
		t.Fatal(err)
	}
	writeUpdatesRollback(t, Rollback{Package: pkg, Spec: pkg + "@latest", Version: "1.2.0"})
	if err := os.RemoveAll(Target(pkg + "@latest")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	n, err := InstallMissing(ctx)
	if err != nil || n != 1 {
		t.Fatalf("InstallMissing = %d, %v; want 1, nil", n, err)
	}
	if v := Installed(pkg + "@latest"); v != "1.2.0" {
		t.Fatalf("installed %s, want the rollback version 1.2.0", v)
	}
	b, err := os.ReadFile(filepath.Join(dir, "bun.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), pkg+"@1.2.0") || strings.Contains(string(b), pkg+"@latest") {
		t.Fatalf("bun was asked for %q, want %s@1.2.0", b, pkg)
	}
}

// keepRollback writes a plugin's version before its update to
// plugin-updates.json, one point per package (a second update replaces the
// first), and Bun's install cache keeps that version rather than pruning it.
func TestRollbackPointKeptForUpdate(t *testing.T) {
	updatesSandbox(t)
	const pkg = "opencode-rollback-auth"
	installedAt(t, pkg, "1.0.0")
	r := keepRollback(Entry{Spec: pkg + "@latest"})
	if r.Package != pkg || r.Version != "1.0.0" || r.Spec != pkg+"@latest" || r.At.IsZero() {
		t.Fatalf("keepRollback = %+v", r)
	}
	if got := readUpdates().Rollback; len(got) != 1 || got[0].Version != "1.0.0" {
		t.Fatalf("rollback on file = %+v", got)
	}
	// a second update replaces the point: only the version before this one
	// is the one a failed update goes back to
	installedAt(t, pkg, "2.0.0")
	keepRollback(Entry{Spec: pkg + "@latest"})
	if got := readUpdates().Rollback; len(got) != 1 || got[0].Version != "2.0.0" {
		t.Fatalf("rollback after a second update = %+v", got)
	}
	// a folder is not updated, and has no point to keep
	if r := keepRollback(Entry{Spec: filepath.Join(t.TempDir(), "mine")}); r.Version != "" {
		t.Fatalf("a folder's rollback = %+v", r)
	}
	if got := readUpdates().Rollback; len(got) != 1 {
		t.Fatalf("a folder changed the rollback points: %+v", got)
	}
}

// pruneInstallCache takes the versions neither installed nor kept as a
// rollback point out of Bun's cache, the rollback one staying: a failed
// update installs it again from there.
func TestPruneKeepsRollbackVersion(t *testing.T) {
	updatesSandbox(t)
	const pkg = "opencode-keeper-auth"
	const scoped = "@magpie-community/opencode-keeper-auth"
	installedAt(t, pkg, "2.0.0")
	installedAt(t, scoped, "2.0.0")
	root := installCacheDir()
	cache := func(name string) string {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Bun's cache: name@version@@registry, a scope's packages in its folder
	keep := cache(pkg + "@1.0.0@@registry")
	cache(pkg + "@2.0.0@@registry")
	gone := cache(pkg + "@0.9.0@@registry")
	scopedKeep := cache(filepath.Join("@magpie-community", "opencode-keeper-auth@1.0.0@@registry"))
	scopedGone := cache(filepath.Join("@magpie-community", "opencode-keeper-auth@0.9.0@@registry"))
	writeUpdatesRollback(t, Rollback{Package: pkg, Spec: pkg + "@latest", Version: "1.0.0"},
		Rollback{Package: scoped, Spec: scoped + "@latest", Version: "1.0.0"})

	pruneInstallCache()
	for _, p := range []string{keep, scopedKeep} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("the rollback version was pruned: %v", err)
		}
	}
	for _, p := range []string{gone, scopedGone} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("a version neither installed nor kept stayed: %v", err)
		}
	}
}

// writeUpdatesRollback writes plugin-updates.json's rollback points.
func writeUpdatesRollback(t *testing.T, rs ...Rollback) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(updatesPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(Updates{Rollback: rs}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(updatesPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// restoreRollback puts back the version a failed update replaced, and does
// nothing when that version never left.
func TestRestoreRollback(t *testing.T) {
	updatesSandbox(t)
	const pkg = "opencode-restore-auth"
	ctx := context.Background()
	installedAt(t, pkg, "1.0.0")
	r := keepRollback(Entry{Spec: pkg + "@latest"})

	// the update replaced the version and failed: the old one is installed
	// again
	installedAt(t, pkg, "2.0.0")
	var asked []string
	was := installVersion
	t.Cleanup(func() { installVersion = was })
	installVersion = func(_ context.Context, p string, v string) error {
		asked = append(asked, p+"@"+v)
		installedAt(t, p, v)
		return nil
	}
	restoreRollback(ctx, r)
	if len(asked) != 1 || asked[0] != pkg+"@1.0.0" || Installed(pkg) != "1.0.0" {
		t.Fatalf("restore asked %v, installed %s", asked, Installed(pkg))
	}
	// already back at that version: nothing to do
	asked = nil
	restoreRollback(ctx, r)
	if len(asked) != 0 {
		t.Fatalf("restore installed again over the version it wanted: %v", asked)
	}
}
