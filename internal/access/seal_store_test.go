package access

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/seal"
)

// caller-keys.json is sealed for the user (Windows): it holds the gateway
// keys' own secrets, and a copy of the file read by another account of the
// machine, or on another machine, is unknown, never the keys. A generation
// magpie writes and a plain one an older magpie left read alike.
func TestCallerKeysSealedForTheUser(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const secret = "sk-synthetic-own-caller-secret"
	sealed := func(path string) []byte {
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
				t.Fatalf("%s reads as plain JSON: a copy of it carries the keys", path)
			}
			if bytes.Contains(b, []byte(secret)) {
				t.Fatalf("%s holds the key in plain bytes", path)
			}
		} else if seal.Sealed(b) || !json.Valid(b) {
			t.Fatalf("off Windows %s is not the JSON it always was: %q", path, b)
		}
		return b
	}
	if _, err := Update("add-key", Change{Name: "Laptop", Secret: secret}); err != nil {
		t.Fatal(err)
	}
	sealed(Path())
	// the key behind the seal, through the package's own read
	if who, ok := Authenticate(secret); !ok || who.KeyName != "Laptop" {
		t.Fatalf("the key behind the seal: %+v (%v)", who, ok)
	}
	// a plaintext generation an older magpie left still reads, and the
	// next write seals it
	plain := `[{"id":"old","name":"Old","secret":"sk-synthetic-old-key","readOnly":true}]`
	if err := os.WriteFile(Path(), []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	if who, ok := Authenticate("sk-synthetic-old-key"); !ok || who.KeyName != "Old" {
		t.Fatalf("a plain generation: %+v (%v)", who, ok)
	}
	if _, err := Update("rename-key", Change{Key: "old", Name: "Older"}); err != nil {
		t.Fatal(err)
	}
	sealed(Path())
	if who, ok := Authenticate("sk-synthetic-old-key"); !ok || who.KeyName != "Older" {
		t.Fatalf("the plain key lost in the sealing write: %+v (%v)", who, ok)
	}
}

// A caller-keys.json sealed for another account or computer is unknown
// here, and says why: moving it aside is what starting over takes, not a
// JSON parse error with the blob in it.
func TestCallerKeysSealedElsewhereSaysWhy(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the seal is the identity off Windows")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	sealed, err := seal.Seal([]byte(`[{"id":"k","name":"K"}]`))
	if err != nil {
		t.Fatal(err)
	}
	sealed[len(sealed)-1] ^= 0xff
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), sealed, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := List(); err == nil || !strings.Contains(err.Error(), "sealed and this account can't open it") {
		t.Fatalf("a store sealed elsewhere read as %v", err)
	}
}
