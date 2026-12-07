package mcpauth

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/seal"
)

// mcp-signins.json is sealed for the user (Windows) as logins.json is: it
// holds the servers' OAuth tokens and the client's secret, and a copy of
// the file read by another account of the machine, or on another machine,
// is unknown, never the sign-ins. A generation magpie writes and a plain
// one an older magpie left read alike, and the last good generation is
// sealed too.
func TestMCPSignInsSealedForTheUser(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	const access, refresh, clientSecret = "synthetic-access-token", "synthetic-refresh-token", "synthetic-client-secret"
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
				t.Fatalf("%s reads as plain JSON: a copy of it carries the sign-ins", path)
			}
			for _, secret := range []string{access, refresh, clientSecret} {
				if bytes.Contains(b, []byte(secret)) {
					t.Fatalf("%s holds %q in plain bytes", path, secret)
				}
			}
		} else if seal.Sealed(b) || !json.Valid(b) {
			t.Fatalf("off Windows %s is not the JSON it always was: %q", path, b)
		}
		return b
	}
	signIn := func(name string, rec *Record) {
		t.Helper()
		if err := update(func(m map[string]*Record) bool { m[name] = rec; return true }); err != nil {
			t.Fatal(err)
		}
	}
	signIn("demo", &Record{
		URL:        "https://demo.example.invalid/mcp",
		TokenURL:   "https://demo.example.invalid/token",
		ClientID:   "client-id",
		Secret:     clientSecret,
		Access:     access,
		Refresh:    refresh,
		At:         1,
		AuthMethod: "client_secret_post",
	})
	sealed(path())
	// the sign-in behind the seal, through the package's own read
	if r, ok := Get("demo"); !ok || r.Access != access || r.Refresh != refresh || r.Secret != clientSecret {
		t.Fatalf("the sign-in behind the seal: %+v (%v)", r, ok)
	}
	// the next write keeps the generation before, sealed too
	signIn("other", &Record{URL: "https://other.example.invalid/mcp", TokenURL: "https://other.example.invalid/token", ClientID: "cid", Access: "synthetic-other", At: 2})
	sealed(path())
	sealed(lastgood.Bak(path()))
	// a plaintext generation an older magpie left still reads, and the
	// next write seals it
	plain := `{"old":{"url":"https://old.example.invalid/mcp","tokenURL":"https://old.example.invalid/token","clientID":"cid","access":"synthetic-old-access","at":3}}`
	if err := os.WriteFile(path(), []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	if r, ok := Get("old"); !ok || r.Access != "synthetic-old-access" {
		t.Fatalf("a plain generation: %+v (%v)", r, ok)
	}
	if err := update(func(m map[string]*Record) bool {
		m["new"] = &Record{URL: "https://new.example.invalid/mcp", Access: "synthetic-new", At: 4}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	sealed(path())
	sealed(lastgood.Bak(path()))
	if r, ok := Get("old"); !ok || r.Access != "synthetic-old-access" {
		t.Fatalf("the plain sign-in lost in the sealing write: %+v (%v)", r, ok)
	}
}

// A sign-in the server no longer reads is kept aside before a new one is
// written (lastgood.KeepBad); when it held a token in the clear, the copy
// is sealed too, its bytes kept: a broken file must not leave the tokens
// readable in the folder.
func TestBadCopyOfAPlaintextGenerationIsSealed(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	const secret = "synthetic-badcopy-refresh"
	good := []byte(`{"old":{"url":"https://old.example.invalid/mcp","access":"synthetic-old","at":1}}`)
	broken := []byte(`{"old":{"url":"https://old.example.invalid/mcp","refresh":"` + secret + `"`)
	if err := os.MkdirAll(filepath.Dir(path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lastgood.Bak(path()), good, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path(), broken, 0o600); err != nil {
		t.Fatal(err)
	}
	// the last good generation lets a new sign-in go on over the broken file
	if err := update(func(m map[string]*Record) bool {
		m["new"] = &Record{URL: "https://new.example.invalid/mcp", Access: "synthetic-new", At: 2}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(path() + ".bad-*")
	if len(kept) != 1 {
		t.Fatalf("the broken sign-ins were kept as %v", kept)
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
			t.Fatalf("%s holds the token in plain bytes", filepath.Base(kept[0]))
		}
	} else if !bytes.Equal(b, broken) {
		t.Fatalf("off Windows %s = %q, want %q", filepath.Base(kept[0]), b, broken)
	}
	if got := seal.Plain(b); !bytes.Equal(got, broken) {
		t.Fatalf("%s reads as %q, want the broken generation %q", filepath.Base(kept[0]), got, broken)
	}
}

// A file sealed for another account or computer is unknown here, and says
// so; a new sign-in is what the user has then, and it is kept: the
// unreadable file is copied aside first, never written over unread.
func TestSignInOverAFileSealedElsewhere(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the seal is the identity off Windows")
	}
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	valid := []byte(`{"old":{"url":"https://old.example.invalid/mcp","access":"synthetic-old","at":1}}`)
	sealed, err := seal.Seal(valid)
	if err != nil {
		t.Fatal(err)
	}
	sealed[len(sealed)-1] ^= 0xff // not this account's or machine's
	if err := os.MkdirAll(filepath.Dir(path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path(), sealed, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, rerr := read(); rerr == nil || !strings.Contains(rerr.Error(), "sealed and this account can't open it") {
		t.Fatalf("a file sealed elsewhere read as %v", rerr)
	}
	if err := update(func(m map[string]*Record) bool {
		m["new"] = &Record{URL: "https://new.example.invalid/mcp", Access: "synthetic-new", At: 2}
		return true
	}); err != nil {
		t.Fatalf("a sign-in over a file sealed elsewhere: %v", err)
	}
	if r, ok := Get("new"); !ok || r.Access != "synthetic-new" {
		t.Fatalf("the new sign-in: %+v (%v)", r, ok)
	}
	kept, _ := filepath.Glob(path() + ".bad-*")
	if len(kept) != 1 {
		t.Fatalf("the unreadable file was not kept aside: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); !seal.Sealed(b) {
		t.Fatalf("%s was left plaintext", filepath.Base(kept[0]))
	}
}
