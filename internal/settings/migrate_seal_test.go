package settings

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/seal"
)

// sealedState asserts that the state file at p is sealed for the user on
// Windows, its bytes kept, or is the plaintext it always was off Windows.
func sealedState(t *testing.T, p, body string) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(b) {
			t.Fatalf("%s is plaintext: %q", filepath.Base(p), b)
		}
		if bytes.Contains(b, []byte(body)) {
			t.Fatalf("%s holds its contents in plain bytes", filepath.Base(p))
		}
	} else if string(b) != body {
		t.Fatalf("off Windows %s = %q, want %q", filepath.Base(p), b, body)
	}
	if got := seal.Plain(b); string(got) != body {
		t.Fatalf("%s reads as %q, want %q", filepath.Base(p), got, body)
	}
}

// An older install's folder (dial) is copied into magpie's folder whole;
// the copies of the files that hold credentials are sealed as their own
// writers seal them, so the copy is not plainer than the file magpie
// writes, and they still read through the seal.
func TestMigrateSealsCopiedState(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	old := filepath.Join(cfg, "dial")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	const token = "synthetic-dial-token"
	state := map[string]string{
		"settings.json":    `{"theme":"dark","githubToken":"` + token + `"}`,
		"caller-keys.json": `[{"id":"k","name":"K","secret":"sk-synthetic-caller"}]`,
		"providers.json":   `{"providers":[]}`,
	}
	for name, body := range state {
		if err := os.WriteFile(filepath.Join(old, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	Migrate()
	for name, body := range state {
		sealedState(t, filepath.Join(Dir(), name), body)
	}
	// the copied settings read behind the seal, through the package's own
	// read
	if s := Load(); s.Theme != "dark" || s.GitHubToken != token {
		t.Fatalf("the copied settings: %+v", s)
	}
}

// Migrate seals the backups an older magpie left plaintext before anything
// reads them: a .bak or a bad generation beside a credential file is no
// plainer than the file, whether or not the user changes anything.
func TestMigrateSealsStoredBackups(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	const token = "synthetic-backup-token"
	stored := map[string]string{
		"settings.json.bak":                    `{"githubToken":"` + token + `"}`,
		"settings.json.bad-20261205-120000":    `{"githubToken":"` + token + `"}`,
		"logins.json.bak":                      `[{"auth":{"refresh_token":"` + token + `"}}]`,
		"mcp-signins.json.bak":                 `{"a":{"access":"` + token + `"}}`,
		"caller-keys.json.bad-20261205-120000": `[{"id":"k","secret":"sk-synthetic"}]`,
	}
	for name, body := range stored {
		if err := os.WriteFile(filepath.Join(Dir(), name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	Migrate()
	for name, body := range stored {
		sealedState(t, filepath.Join(Dir(), name), body)
	}
}

// A stash.json an older magpie left plaintext holds every agent's original
// config, keys included: the start-up scan seals it before anything reads
// it, and its own reader (agent's, through seal.Plain) still finds it.
func TestMigrateSealsAPlainStash(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"claude.was":"sk-their-own"}`
	if err := os.WriteFile(filepath.Join(Dir(), "stash.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	Migrate()
	sealedState(t, filepath.Join(Dir(), "stash.json"), body)
}
