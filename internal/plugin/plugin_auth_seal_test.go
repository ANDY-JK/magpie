package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/seal"
	"github.com/yetone/magpie/internal/settings"
)

// sandboxAuth adds the fake plugin, whose provider id is fakeco, and signs
// it in once: what every test here needs to have a sign-in on disk.
func sandboxAuth(t *testing.T, ctx context.Context) {
	t.Helper()
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, "fakeco", map[string]any{"type": "api", "key": "secret-api-key"}); err != nil {
		t.Fatal(err)
	}
}

// The sign-ins are sealed at rest under plugin-auth.key: neither
// plugin-auth.json nor its .bak nor a kept-aside bad generation is plain
// JSON, and the key travels to the host in its init config. Go and the
// host read and write the same bytes, and a new host reads back what an
// old one saved.
func TestAuthFileSealedAtRest(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sandboxAuth(t, ctx)
	// a second write: the first generation becomes the .bak
	if _, err := Import(ctx, "otherco", map[string]any{"type": "api", "key": "other-secret"}); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(AuthPath())
	if err != nil {
		t.Fatal(err)
	}
	if !authEncrypted(raw) || json.Valid(raw) {
		t.Fatalf("plugin-auth.json is not sealed: %d bytes starting %q", len(raw), raw[:min(len(raw), 8)])
	}
	for _, secret := range []string{"secret-api-key", "other-secret", "fakeco"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("plugin-auth.json holds %q in the clear", secret)
		}
	}
	bak, err := os.ReadFile(lastgood.Bak(AuthPath()))
	if err != nil {
		t.Fatal(err)
	}
	if !authEncrypted(bak) {
		t.Fatalf("plugin-auth.json.bak is not sealed")
	}
	for _, secret := range []string{"secret-api-key", "fakeco"} {
		if bytes.Contains(bak, []byte(secret)) {
			t.Fatalf("plugin-auth.json.bak holds %q in the clear", secret)
		}
	}

	// the key: 32 bytes, sealed for the user where the seal is real
	keyBytes, err := authKey()
	if err != nil || len(keyBytes) != 32 {
		t.Fatalf("authKey = %x, %v", keyBytes, err)
	}
	keyFile, err := os.ReadFile(AuthKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	if seal.NotWindows {
		if !bytes.Equal(keyFile, keyBytes) {
			t.Fatalf("off Windows the key file is not the identity seal: %d bytes", len(keyFile))
		}
	} else if !seal.Sealed(keyFile) {
		t.Fatalf("the key file isn't sealed for the user")
	}
	fi, err := os.Stat(AuthKeyPath())
	if err != nil {
		t.Fatalf("plugin-auth.key: %v", err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("plugin-auth.key is %v", fi.Mode().Perm())
	}

	// Go reads what the host saved, and a new host reads it back
	if !SignedIn("fakeco") {
		t.Fatal("Go reads the sealed sign-in as none")
	}
	Restart()
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if !SignedIn("fakeco") {
		t.Fatal("a new host didn't read the sealed sign-in back")
	}

	// Go writes the store too when no host runs (SignOut), sealed as the
	// host seals it; the next host reads that and writes beside it
	Restart()
	if err := SignOut(ctx, "fakeco", ""); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(AuthPath())
	if err != nil || !authEncrypted(raw) {
		t.Fatalf("SignOut wrote an unsealed plugin-auth.json: %v, %d bytes", err, len(raw))
	}
	// the host reads a store Go sealed: its sign-out finds the account and
	// removes it, writing the empty store back sealed
	if err := writeAuthFile(map[string]json.RawMessage{"fakeco": json.RawMessage(`{"type":"api","key":"from-go"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if err := SignOut(ctx, "fakeco", ""); err != nil {
		t.Fatal(err)
	}
	if SignedIn("fakeco") {
		t.Fatal("the host didn't read the store Go sealed")
	}
	if _, err := Import(ctx, "fakeco", map[string]any{"type": "api", "key": "after-go"}); err != nil {
		t.Fatal(err)
	}
	if got := authFile(t)["fakeco"]; got["key"] != "after-go" {
		t.Fatalf("the host didn't read Go's sealed store: %v", got)
	}
	bak, err = os.ReadFile(lastgood.Bak(AuthPath()))
	if err != nil || !authEncrypted(bak) {
		t.Fatalf("the .bak Go kept isn't sealed: %v", err)
	}
}

// plugin-auth.json and its .bak as an older magpie left them: plain JSON.
// The first host start seals both in place, their sign-ins kept, before
// anything reads them.
func TestPlainAuthFileSealedOnHostStart(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), []byte(`{"fakeco":{"type":"api","key":"plain-secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lastgood.Bak(AuthPath()), []byte(`{"other":{"type":"api","key":"bak-secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// a bad generation an older magpie kept aside: what it couldn't read,
	// a token cut short in it, has to be sealed too
	badPath := AuthPath() + ".bad-20260101-000000"
	bad := []byte(`{"fakeco":{"type":"oauth","refresh":"bad-secret`)
	if err := os.WriteFile(badPath, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	// temp files a crash left from writes of the store: writeDurable's
	// .tmp-<pid> and steady's .<base>.*
	temps := map[string][]byte{
		AuthPath() + ".tmp-4242": []byte(`{"fakeco":{"type":"oauth","refresh":"tmp-secret`),
		filepath.Join(filepath.Dir(AuthPath()), ".plugin-auth.json.123456"): []byte(`{"fakeco":{"type":"api","key":"steady-secret"}}`),
	}
	for p, b := range temps {
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	abs, _ := filepath.Abs("testdata/fake/index.js")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	// starting the host seals the plaintext generation before it reads it
	if _, err := Providers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{AuthPath(), lastgood.Bak(AuthPath())} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !authEncrypted(b) {
			t.Fatalf("%s wasn't sealed: %d bytes", filepath.Base(p), len(b))
		}
		for _, secret := range []string{"plain-secret", "bak-secret"} {
			if bytes.Contains(b, []byte(secret)) {
				t.Fatalf("%s holds %q in the clear", filepath.Base(p), secret)
			}
		}
	}
	if got := authFile(t)["fakeco"]; got["key"] != "plain-secret" {
		t.Fatalf("the migrated sign-in is %v", got)
	}
	bak, _ := os.ReadFile(lastgood.Bak(AuthPath()))
	plain, err := decryptAuth(bak)
	if err != nil {
		t.Fatal(err)
	}
	var kept map[string]map[string]any
	if err := json.Unmarshal(plain, &kept); err != nil || kept["other"]["key"] != "bak-secret" {
		t.Fatalf("the migrated .bak is %v, %v", kept, err)
	}
	sealedBad, err := os.ReadFile(badPath)
	if err != nil {
		t.Fatal(err)
	}
	if !authEncrypted(sealedBad) {
		t.Fatal("the bad generation an older magpie kept is still in the clear")
	}
	if got, err := decryptAuth(sealedBad); err != nil || !bytes.Equal(got, bad) {
		t.Fatalf("the migrated bad generation opens as %q, %v", got, err)
	}
	for p, want := range temps {
		sealed, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !authEncrypted(sealed) {
			t.Fatalf("%s is still in the clear", filepath.Base(p))
		}
		if got, err := decryptAuth(sealed); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("the migrated %s opens as %q, %v", filepath.Base(p), got, err)
		}
	}
}

// A plaintext plugin-auth.json is sealed even when nothing runs in the
// host: all plugins switched off, or only in-magpie ones, means no host is
// started, and an upgrade must not leave the sign-ins in the clear until a
// plugin is switched on again.
func TestPlainAuthFileSealedWithNoHostPlugin(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), []byte(`{"fakeco":{"type":"api","key":"plain-secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// one plugin, switched off: no plugin runs in the host
	if err := save(List{Plugins: []Entry{{Spec: "opencode-someone@1.0.0", Off: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Providers(ctx); err != nil {
		t.Fatalf("Providers: %v", err)
	}
	b, err := os.ReadFile(AuthPath())
	if err != nil {
		t.Fatal(err)
	}
	if !authEncrypted(b) || bytes.Contains(b, []byte("plain-secret")) {
		t.Fatalf("plugin-auth.json wasn't sealed without a host: %d bytes", len(b))
	}
	if got := authFile(t)["fakeco"]; got["key"] != "plain-secret" {
		t.Fatalf("the migrated sign-in is %v", got)
	}
}

// A key file replaced with another valid key leaves the sign-ins unknown,
// never none: nothing is overwritten, the host still runs, and restoring
// the key reads them back.
func TestWrongAuthKeyFailsClosed(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sandboxAuth(t, ctx)
	before, err := os.ReadFile(AuthPath())
	if err != nil {
		t.Fatal(err)
	}
	goodKey, err := os.ReadFile(AuthKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	wrong, err := seal.Seal(bytes.Repeat([]byte{7}, authKeyLen))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthKeyPath(), wrong, 0o600); err != nil {
		t.Fatal(err)
	}

	Restart()
	if _, err := Providers(ctx); err != nil {
		t.Fatalf("a wrong key broke the host: %v", err)
	}
	if after, err := os.ReadFile(AuthPath()); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("a wrong key wrote %d bytes over the sign-ins: %v", len(after), err)
	}
	if SignedIn("fakeco") {
		t.Fatal("a wrong key read the sign-ins as known")
	}
	if _, err := readAuthFile(); err == nil {
		t.Fatal("a wrong key read plugin-auth.json as text")
	}
	// a sign-in under the wrong key is refused, never written over the
	// accounts it couldn't read
	if _, err := Import(ctx, "newco", map[string]any{"type": "api", "key": "new-secret"}); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("a sign-in over sign-ins it couldn't read: %v", err)
	}
	if after, _ := os.ReadFile(AuthPath()); !bytes.Equal(after, before) {
		t.Fatal("a sign-in under a wrong key changed plugin-auth.json")
	}
	// magpie's own sign-out (the host stopped) refuses to write over them
	Restart()
	if err := SignOut(ctx, "fakeco", ""); err == nil {
		t.Fatal("magpie's sign-out wrote over sign-ins it couldn't read")
	}
	if after, _ := os.ReadFile(AuthPath()); !bytes.Equal(after, before) {
		t.Fatal("a wrong key changed plugin-auth.json while refusing")
	}
	// a read never makes a key of its own to replace the one that's gone:
	// the sign-ins stay unknown and the file untouched
	if err := os.Remove(AuthKeyPath()); err != nil {
		t.Fatal(err)
	}
	if _, err := readAuthFile(); err == nil {
		t.Fatal("a missing key read plugin-auth.json as text")
	}
	if _, err := os.Stat(AuthKeyPath()); !os.IsNotExist(err) {
		t.Fatalf("a read made a key to replace the missing one: %v", err)
	}
	if after, _ := os.ReadFile(AuthPath()); !bytes.Equal(after, before) {
		t.Fatal("a missing key changed plugin-auth.json")
	}

	// the key that sealed them reads them back, and the bytes never changed
	if err := os.WriteFile(AuthKeyPath(), goodKey, 0o600); err != nil {
		t.Fatal(err)
	}
	Restart()
	if !SignedIn("fakeco") {
		t.Fatal("restoring the key didn't read the sign-ins back")
	}
	if after, _ := os.ReadFile(AuthPath()); !bytes.Equal(after, before) {
		t.Fatal("the sign-ins changed while the key was wrong")
	}
	// with the key back, a sign-in is saved beside the accounts it couldn't
	// read, and they are still there
	if _, err := Import(ctx, "newco", map[string]any{"type": "api", "key": "new-secret"}); err != nil {
		t.Fatal(err)
	}
	if all := authFile(t); all["fakeco"]["key"] != "secret-api-key" || all["newco"]["key"] != "new-secret" {
		t.Fatalf("after the key came back: %v", all)
	}
}

// A generation that doesn't read is kept aside sealed: a token cut short by
// a crash, or a zeroed file, never lands beside the store readable.
func TestBadAuthFileKeptSealed(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sandboxAuth(t, ctx)
	// a second write: the .bak now holds the first account
	if _, err := Import(ctx, "fakeco", map[string]any{"type": "api", "key": "second"}); err != nil {
		t.Fatal(err)
	}
	// a crash's cut-off plaintext, as an older magpie could leave it
	bad := []byte(`{"fakeco":{"type":"oauth","refresh":"cut-secret`)
	if err := os.WriteFile(AuthPath(), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	// the .bak still reads, so a sign-in is added and the main is replaced,
	// its bad copy kept aside first
	if _, err := Import(ctx, "fakeco", map[string]any{"type": "api", "key": "third"}); err != nil {
		t.Fatal(err)
	}
	kept, err := filepath.Glob(AuthPath() + ".bad-*")
	if err != nil || len(kept) != 1 {
		t.Fatalf("the bad generation wasn't kept: %v, %v", kept, err)
	}
	sealed, err := os.ReadFile(kept[0])
	if err != nil {
		t.Fatal(err)
	}
	if !authEncrypted(sealed) {
		t.Fatalf("the bad generation was kept in the clear")
	}
	plain, err := decryptAuth(sealed)
	if err != nil || !bytes.Equal(plain, bad) {
		t.Fatalf("the kept generation opens as %q, %v", plain, err)
	}
	if raw, err := os.ReadFile(AuthPath()); err != nil || !authEncrypted(raw) {
		t.Fatalf("the rewritten plugin-auth.json isn't sealed: %v", err)
	}
	if !strings.Contains(string(mustDecrypt(t, AuthPath())), "third") {
		t.Fatalf("the sign-in added over the bad file wasn't kept")
	}
}

// mustDecrypt is p's text under the store's key.
func mustDecrypt(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := decryptAuth(b)
	if err != nil {
		t.Fatal(err)
	}
	return plain
}

// An empty key file is not a writer's to replace: another magpie may be
// linking the real key into place, and a reader that removed the file would
// make the two write under different keys. The read fails closed and leaves
// the file as it is.
func TestEmptyAuthKeyIsNotReplaced(t *testing.T) {
	sandbox(t)
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthKeyPath(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if key, err := authKey(); err == nil || len(key) != 0 {
		t.Fatalf("authKey = %x, %v; want an error and no key", key, err)
	}
	if b, err := os.ReadFile(AuthKeyPath()); err != nil || len(b) != 0 {
		t.Fatalf("the empty key file was changed: %d bytes, %v", len(b), err)
	}
}
