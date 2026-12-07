package davsync

import (
	"bytes"
	"encoding/json"
	"os"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/seal"
)

// sync.json is sealed for the user (Windows): it holds the sync server's
// password or S3 secret and the passphrase the backup is sealed with, and
// a copy of the file read by another account of the machine, or on another
// machine, is unknown. A generation magpie writes and a plain one an older
// magpie left read alike, and both of the file's writers seal.
func TestSyncConfigSealedForTheUser(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const password, passphrase = "synthetic-server-password", "synthetic-passphrase"
	sealed := func() []byte {
		t.Helper()
		b, err := os.ReadFile(path("sync.json"))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			if !seal.Sealed(b) {
				t.Fatalf("sync.json is not sealed: %q", b)
			}
			if json.Valid(b) {
				t.Fatalf("sync.json reads as plain JSON: a copy of it carries the password")
			}
			if bytes.Contains(b, []byte(password)) {
				t.Fatal("sync.json holds the server's password in plain bytes")
			}
		} else if seal.Sealed(b) || !json.Valid(b) {
			t.Fatalf("off Windows sync.json is not the JSON it always was: %q", b)
		}
		return b
	}
	c := Config{URL: "https://dav.example.invalid/dav/", User: "me", Password: password, Passphrase: passphrase}
	if err := Configure(c); err != nil {
		t.Fatal(err)
	}
	sealed()
	// the setup behind the seal, through the package's own read
	if got, ok := Load(); !ok || got.URL != c.URL || got.Password != password || got.Passphrase != passphrase {
		t.Fatalf("the setup behind the seal: %+v (%v)", got, ok)
	}
	// SetAuto writes sync.json too, sealed
	if err := SetAuto(15); err != nil {
		t.Fatal(err)
	}
	sealed()
	if got, ok := Load(); !ok || got.AutoEvery != 15 {
		t.Fatalf("after SetAuto: %+v (%v)", got, ok)
	}
	// a plaintext generation an older magpie left still reads, and the
	// next write seals it
	plain := `{"url":"https://old.example.invalid/dav/","user":"me","password":"synthetic-old-password","passphrase":"old passphrase"}`
	if err := os.WriteFile(path("sync.json"), []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := Load(); !ok || got.Password != "synthetic-old-password" {
		t.Fatalf("a plain generation: %+v (%v)", got, ok)
	}
	if err := Configure(Config{URL: "https://old.example.invalid/dav/", User: "me", Password: "synthetic-new-password", Passphrase: "new passphrase"}); err != nil {
		t.Fatal(err)
	}
	sealed()
}
