package gui

import (
	"bytes"
	"encoding/json"
	"os"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/seal"
)

// web-page.json is sealed for the user (Windows): its key opens every
// setting and key magpie has, and a copy of the file read by another
// account of the machine, or on another machine, carries no key. A
// generation magpie writes and a plain one an older magpie left read
// alike.
func TestAppPageFileSealedForTheUser(t *testing.T) {
	onePortHome(t)
	key := NewWebKey()
	sealed := func() []byte {
		t.Helper()
		b, err := os.ReadFile(appPageFile())
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			if !seal.Sealed(b) {
				t.Fatalf("web-page.json is not sealed: %q", b)
			}
			if json.Valid(b) {
				t.Fatalf("web-page.json reads as plain JSON: a copy of it carries the key")
			}
			if bytes.Contains(b, []byte(key)) {
				t.Fatal("web-page.json holds the key in plain bytes")
			}
		} else if seal.Sealed(b) || !json.Valid(b) {
			t.Fatalf("off Windows web-page.json is not the JSON it always was: %q", b)
		}
		return b
	}
	want := appPageConf{Mode: "local", Port: 3444, Key: key}
	if err := saveAppPage(want); err != nil {
		t.Fatal(err)
	}
	sealed()
	// the choice and key behind the seal, through the package's own read
	if got, err := loadAppPage(); err != nil || got != want {
		t.Fatalf("the page's setup behind the seal: %+v, %v", got, err)
	}
	// a plaintext generation an older magpie left still reads, and the
	// next write seals it
	plainKey := NewWebKey()
	plain := `{"mode":"lan","port":3445,"key":"` + plainKey + `"}`
	if err := os.WriteFile(appPageFile(), []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadAppPage()
	if err != nil || got.Mode != "lan" || got.Port != 3445 || got.Key != plainKey {
		t.Fatalf("a plain generation: %+v, %v", got, err)
	}
	if err := saveAppPage(got); err != nil {
		t.Fatal(err)
	}
	key = plainKey
	sealed()
}
