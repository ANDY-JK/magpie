package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/seal"
)

// stash.json holds every agent's original config, keys included, so each
// generation magpie writes is sealed for the user (internal/seal, Windows;
// the identity elsewhere) — but the readers that don't go through stashLoad
// (stepcode's, zcode's) read through seal.Plain too, and a plain stash an
// older magpie left is still read and only sealed on the next write.
func TestStashSealedAndReadBack(t *testing.T) {
	stashHome(t)
	stash(map[string]string{
		"claude.was":       "sk-their-own",
		"zcode.web_search": "gpt-5.1\nglm-5",
	})
	p := stashPath()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(raw) {
			t.Fatalf("stash.json is not sealed: %q", raw)
		}
		if json.Valid(raw) {
			t.Fatal("stash.json reads as plain JSON: a copy of it carries the keys")
		}
	}
	// every reader: the stash itself, stepcode's and zcode's own
	if got := stashLoad(); got["claude.was"] != "sk-their-own" {
		t.Fatalf("stashLoad after the seal: %v", got)
	}
	m, err := stepcodeReadStash()
	if err != nil || m["claude.was"] != "sk-their-own" {
		t.Fatalf("stepcodeReadStash after the seal: %v, %v", m, err)
	}
	if got, ok := zcodeSearched(); !ok || !got["gpt-5.1"] || !got["glm-5"] {
		t.Fatalf("zcodeSearched after the seal: %v, %v", got, ok)
	}
}

// A plain stash an older magpie left is read as it is (the seal is read
// through), and the write that follows seals it. A sealed generation is
// not a file that "doesn't parse": writing again keeps no .bad-* copy of
// it, which would be a plaintext copy of every agent's originals.
func TestPlainStashReadThenSealed(t *testing.T) {
	stashHome(t)
	p := stashPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	plain := []byte(`{"claude.was":"sk-their-own"}`)
	if err := os.WriteFile(p, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := stashLoad(); got["claude.was"] != "sk-their-own" {
		t.Fatalf("a plain stash wasn't read: %v", got)
	}
	if m, err := stepcodeReadStash(); err != nil || m["claude.was"] != "sk-their-own" {
		t.Fatalf("a plain stash wasn't read by stepcode: %v, %v", m, err)
	}
	// the next change seals it
	stash(map[string]string{"pi.was": "x"})
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && !seal.Sealed(raw) {
		t.Fatalf("the plain stash wasn't sealed on the next write: %q", raw)
	}
	if got := stashLoad(); got["claude.was"] != "sk-their-own" || got["pi.was"] != "x" {
		t.Fatalf("after the sealing write: %v", got)
	}
	// a second write over a sealed generation keeps nothing aside
	forget("pi.was")
	if bad, _ := filepath.Glob(p + ".bad-*"); len(bad) != 0 {
		t.Fatalf("a sealed generation was copied aside as unreadable: %v", bad)
	}
}
