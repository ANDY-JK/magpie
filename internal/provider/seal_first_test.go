package provider

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/seal"
)

// statedFile is a file the user's credentials live in, or the last good
// generation kept from one: on Windows it is a sealed blob another account
// of the machine, or magpie on another machine, can't read back; off
// Windows the seal is the identity and it is the JSON it always was.
func statedFile(t *testing.T, path, secret string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(b) {
			t.Fatalf("%s is not sealed: %q", path, b)
		}
		if json.Valid(b) {
			t.Fatalf("%s reads as plain JSON: a copy of it carries the credentials", path)
		}
		if bytes.Contains(b, []byte(secret)) {
			t.Fatalf("%s holds %q in plain bytes", path, secret)
		}
	} else if seal.Sealed(b) || !json.Valid(b) {
		t.Fatalf("off Windows %s is not the JSON it always was: %q", path, b)
	}
}

// The first save over an older magpie's plaintext providers.json,
// logins.json or migrations.json seals the file, and the last good
// generation kept from it: the upgrade leaves no plaintext copy of the
// keys or sign-ins in a .bak beside the file.
func TestFirstSealSealsThePlaintextBackup(t *testing.T) {
	t.Run("providers", func(t *testing.T) {
		providerFileHome(t)
		t.Setenv("MAGPIE_NO_ACCOUNTS", "")
		const secret = "synthetic-plain-provider-key"
		if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
			t.Fatal(err)
		}
		plain := `{"providers":[{"id":"old","name":"Old","chat":"https://old.example.invalid","key":"` + secret + `"}]}`
		if err := os.WriteFile(Path(), []byte(plain), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Save(Provider{ID: "new", Name: "New", Chat: "https://new.example.invalid/v1", Key: "sk-synthetic-new"}); err != nil {
			t.Fatal(err)
		}
		statedFile(t, Path(), secret)
		statedFile(t, lastgood.Bak(Path()), secret)
		ps, err := Stored()
		if err != nil || len(ps) != 2 {
			t.Fatalf("the providers after the seal: %+v, %v", ps, err)
		}
	})
	t.Run("logins", func(t *testing.T) {
		providerFileHome(t)
		t.Setenv("MAGPIE_NO_ACCOUNTS", "")
		const secret = "synthetic-plain-refresh"
		if err := os.MkdirAll(filepath.Dir(loginsPath()), 0o755); err != nil {
			t.Fatal(err)
		}
		plain := `[{"agent":"codex","user":"old@example.invalid","auth":{"refresh_token":"` + secret + `"}}]`
		if err := os.WriteFile(loginsPath(), []byte(plain), 0o600); err != nil {
			t.Fatal(err)
		}
		saveLogins(t, savedLogin{Agent: "codex", User: "new@example.invalid", Auth: json.RawMessage(`{"refresh_token":"synthetic-new"}`)})
		statedFile(t, loginsPath(), secret)
		statedFile(t, lastgood.Bak(loginsPath()), secret)
		if ls := readLogins(); len(ls) != 1 || ls[0].User != "new@example.invalid" {
			t.Fatalf("the accounts after the seal: %+v", ls)
		}
	})
	t.Run("migrations", func(t *testing.T) {
		providerFileHome(t)
		t.Setenv("MAGPIE_NO_ACCOUNTS", "")
		lastgood.Reset()
		t.Cleanup(lastgood.Reset)
		const secret = "synthetic-plain-migration"
		if err := os.MkdirAll(filepath.Dir(migrationsPath()), 0o755); err != nil {
			t.Fatal(err)
		}
		plain := `{"devin":{"state":"plugin","package":"` + MovePackage("devin") + `","backup":[{"agent":"devin","user":"old@example.invalid","auth":{"token":"` + secret + `"}}]}}`
		if err := os.WriteFile(migrationsPath(), []byte(plain), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := setMigration("grok", func(m *Migration) { m.State, m.Package = MovePlugin, MovePackage("grok") }); err != nil {
			t.Fatal(err)
		}
		statedFile(t, migrationsPath(), secret)
		statedFile(t, lastgood.Bak(migrationsPath()), secret)
		if m, ok := MigrationOf("devin"); !ok || !migrationSays(m, secret) {
			t.Fatalf("the migration after the seal: %+v (%v)", m, ok)
		}
	})
}

// A providers.json that doesn't parse is kept aside before the save writes
// over it (lastgood.KeepBad); when that generation held a key in the clear,
// the copy beside the file is sealed too, its bytes kept: a broken file
// must not leave the keys readable in magpie's folder.
func TestBadCopyOfAPlaintextGenerationIsSealed(t *testing.T) {
	providerFileHome(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "")
	const secret = "synthetic-badcopy-provider-key"
	good := []byte(`{"providers":[]}`)
	broken := []byte(`{"providers":[{"id":"old","name":"Old","chat":"https://old.example.invalid","key":"` + secret + `"}`)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lastgood.Bak(Path()), good, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), broken, 0o600); err != nil {
		t.Fatal(err)
	}
	// the last good generation lets the save go on over the broken file
	if err := Save(Provider{ID: "new", Name: "New", Chat: "https://new.example.invalid/v1", Key: "sk-synthetic-new"}); err != nil {
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(Path() + ".bad-*")
	if len(kept) != 1 {
		t.Fatalf("the broken providers were kept as %v", kept)
	}
	b, err := os.ReadFile(kept[0])
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(b) {
			t.Fatalf("%s is plaintext: %q", filepath.Base(kept[0]), b)
		}
		if bytes.Contains(b, []byte(secret)) {
			t.Fatalf("%s holds the key in plain bytes", filepath.Base(kept[0]))
		}
	} else if !bytes.Equal(b, broken) {
		t.Fatalf("off Windows %s = %q, want %q", filepath.Base(kept[0]), b, broken)
	}
	if got := seal.Plain(b); !bytes.Equal(got, broken) {
		t.Fatalf("%s reads as %q, want the broken generation %q", filepath.Base(kept[0]), got, broken)
	}
}
