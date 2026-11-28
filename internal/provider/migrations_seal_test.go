package provider

import (
	"bytes"
	"encoding/json"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/seal"
)

const migrationSecret = "synthetic-migration-secret"

// migrations.json keeps a moved built-in's whole sign-ins: its backup of
// logins.json's accounts (savedLogin.Auth), what it took from the built-in
// (Kiro's plain key), and the plugin's own auth a moved account had before
// (Was). On Windows the file is sealed as logins.json is, so another
// account of the machine or a copy of it reads nothing; a plain generation
// an older magpie left still reads, and the next write seals it (D1).
func TestMigrationsSealForTheUser(t *testing.T) {
	providerFileHome(t)
	lastgood.Reset()
	t.Cleanup(lastgood.Reset)
	freshMigration := Migration{
		State:   MovePlugin,
		Package: MovePackage("kiro"),
		At:      time.Now().UTC().Truncate(time.Second),
		Kept:    json.RawMessage(`{"accessKey":"` + migrationSecret + `"}`),
		Backup: []savedLogin{{
			Agent: "kiro", User: "me@example.com",
			Auth: json.RawMessage(`{"accessKey":"` + migrationSecret + `"}`),
		}},
		Accounts: []movedAccount{{
			Key: "kiro#me@example.com", User: "me@example.com",
			Was: map[string]any{"accessKey": migrationSecret},
		}},
	}
	if err := setMigration("kiro", func(m *Migration) { *m = freshMigration }); err != nil {
		t.Fatal(err)
	}
	sealedFile := func(path string) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			if !seal.Sealed(b) {
				t.Fatalf("%s is not sealed: %q", path, bytes.TrimSpace(b))
			}
			if json.Valid(b) {
				t.Fatalf("%s reads as plain JSON: a copy of it carries the sign-ins", path)
			}
			if bytes.Contains(b, []byte(migrationSecret)) {
				t.Fatalf("%s holds %q in plain bytes", path, migrationSecret)
			}
		} else if seal.Sealed(b) || !json.Valid(b) {
			t.Fatalf("off Windows %s is not the JSON it always was", path)
		}
	}
	sealedFile(migrationsPath())
	// the sealed generation reads back as it was written
	if m, ok := MigrationOf("kiro"); !ok || !migrationSays(m, migrationSecret) {
		t.Fatalf("the migration behind the seal: %+v", m)
	}
	// the next write keeps it as .bak, sealed too
	if err := setMigration("zed", func(m *Migration) { m.State, m.Package = MovePlugin, MovePackage("zed") }); err != nil {
		t.Fatal(err)
	}
	sealedFile(lastgood.Bak(migrationsPath()))
	// a broken main file falls back to that sealed .bak: parseMigrations
	// unseals before JSON, as logins.json's parse does
	if err := os.WriteFile(migrationsPath(), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	if m, ok := MigrationOf("kiro"); !ok || !migrationSays(m, migrationSecret) {
		t.Fatalf("a zeroed migrations.json fell back to %+v (found %v), want the sealed .bak", m, ok)
	}
	// a plain generation an older magpie left (or another machine read
	// here) still reads, and the next write seals it
	plain := `{"devin":{"state":"plugin","package":"` + MovePackage("devin") + `","backup":[{"agent":"devin","user":"old@example.com","auth":{"token":"` + migrationSecret + `"}}]}}`
	if err := os.WriteFile(migrationsPath(), []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	if m, ok := MigrationOf("devin"); !ok || !migrationSays(m, migrationSecret) {
		t.Fatalf("the plain generation: %+v (found %v)", m, ok)
	}
	if err := setMigration("grok", func(m *Migration) { m.State, m.Package = MovePlugin, MovePackage("grok") }); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(migrationsPath())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(plain)) {
		t.Fatal("the plain generation is still on the disk after a write")
	}
	sealedFile(migrationsPath())
	if m, ok := MigrationOf("devin"); !ok || !migrationSays(m, migrationSecret) {
		t.Fatalf("the plain generation lost in the sealing write: %+v (found %v)", m, ok)
	}
}

func migrationSays(m Migration, secret string) bool {
	b, err := json.Marshal(m)
	return err == nil && bytes.Contains(b, []byte(secret))
}
