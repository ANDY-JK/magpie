package plugin

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/seal"
	"github.com/yetone/magpie/internal/settings"
)

// A plugin's options may hold a key or a token, so plugins.json is sealed
// for the user as providers.json is; the host reads the list from magpie's
// init config, never the file (host.js names no state file), and what was
// written reads back whole.
func TestPluginsJSONSealedAtRest(t *testing.T) {
	storeSandbox(t)
	in := List{Plugins: []Entry{{
		Spec:    "some-plugin",
		Options: map[string]any{"headers": map[string]any{"Authorization": "Bearer sk-plugin-own"}},
	}}}
	if err := save(in); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(listPath())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(b) {
			t.Fatalf("plugins.json is not sealed on Windows: %q", b)
		}
	} else if seal.Sealed(b) {
		t.Fatal("off Windows the file is sealed")
	}
	got := Load()
	if len(got.Plugins) != 1 || got.Plugins[0].Spec != "some-plugin" {
		t.Fatalf("the list read back as %+v", got.Plugins)
	}
	h, _ := got.Plugins[0].Options["headers"].(map[string]any)
	if h["Authorization"] != "Bearer sk-plugin-own" {
		t.Fatalf("the option read back as %v", got.Plugins[0].Options)
	}
}

// A plain plugins.json an older magpie left still reads, and the next save
// seals it and its last good generation.
func TestPlainPluginsJSONStillReadsAndIsSealedByTheNextSave(t *testing.T) {
	storeSandbox(t)
	writeList(t, `{"plugins":[{"spec":"old","options":{"k":"sk-old"}}]}`)
	if got := Load(); len(got.Plugins) != 1 || got.Plugins[0].Spec != "old" {
		t.Fatalf("a plain plugins.json read as %+v", got.Plugins)
	}
	if err := save(Load()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(listPath())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && !seal.Sealed(b) {
		t.Fatalf("the next save left plugins.json plain: %q", b)
	}
	// the last good generation kept from the plaintext file is sealed too,
	// not left beside it as a plainer copy of the options
	bak, err := os.ReadFile(lastgood.Bak(listPath()))
	if err != nil {
		t.Fatalf("the last good generation: %v", err)
	}
	if runtime.GOOS == "windows" && !seal.Sealed(bak) {
		t.Fatalf("plugins.json.bak is plain after the save: %q", bak)
	}
}

// An older magpie's plaintext plugins.json.bak and .bad-<time> are sealed
// at start-up, before anything reads them, as the other state files' are:
// they can hold a plugin's token as the file does.
func TestMigrateSealsPlainPluginsBackups(t *testing.T) {
	storeSandbox(t)
	writeList(t, `{"plugins":[{"spec":"now"}]}`)
	for _, name := range []string{lastgood.Bak(listPath()), listPath() + ".bad-2026-01-01"} {
		if err := os.WriteFile(name, []byte(`{"plugins":[{"spec":"older","options":{"k":"sk-oldbak"}}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	settings.Migrate()
	for _, name := range []string{listPath(), lastgood.Bak(listPath()), listPath() + ".bad-2026-01-01"} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" && !seal.Sealed(b) {
			t.Fatalf("%s is still plaintext after Migrate: %q", filepath.Base(name), b)
		}
	}
	// the sealed main file still reads as the list it held
	if got := Load(); len(got.Plugins) != 1 || got.Plugins[0].Spec != "now" {
		t.Fatalf("the migrated plugins.json read as %+v", got.Plugins)
	}
}
