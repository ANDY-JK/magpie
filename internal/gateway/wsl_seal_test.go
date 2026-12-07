package gateway

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/seal"
)

// The wsl-key is the gateway's own credential: it is sealed for the user
// as providers.json is, and still reads back.
func TestWSLKeySealedAtRest(t *testing.T) {
	fresh(t)
	wslKey.Lock()
	wslKey.v, wslKey.at = "", ""
	wslKey.Unlock()
	key := WSLKey()
	if key == "" {
		t.Fatal("no WSL key was made")
	}
	b, err := os.ReadFile(wslKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(b) {
			t.Fatalf("wsl-key is not sealed on Windows: %q", b)
		}
	} else if seal.Sealed(b) {
		t.Fatal("off Windows the file is sealed")
	}
	// another look, the cache emptied as after a restart, reads it back
	wslKey.Lock()
	wslKey.v, wslKey.at = "", ""
	wslKey.Unlock()
	if got := WSLKey(); got != key {
		t.Fatalf("the key read back as %q, want %q", got, key)
	}
}

// A plain wsl-key an older magpie made still reads, the same key is kept
// (a new one is not made over it), and the file is sealed by that read so
// it doesn't stay plaintext until a save that may never come.
func TestPlainWSLKeyStillReads(t *testing.T) {
	fresh(t)
	old := wslKeyPrefix + "0123456789abcdef0123456789abcdef"
	if err := os.MkdirAll(filepath.Dir(wslKeyPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wslKeyPath(), []byte(old+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wslKey.Lock()
	wslKey.v, wslKey.at = "", ""
	wslKey.Unlock()
	if got := WSLKey(); got != old {
		t.Fatalf("a plain wsl-key read as %q, want %q", got, old)
	}
	b, err := os.ReadFile(wslKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(b) {
			t.Fatalf("a legacy plaintext wsl-key is still plaintext after WSLKey read it: %q", b)
		}
	} else if seal.Sealed(b) {
		t.Fatal("off Windows the file is sealed")
	}
	// and the sealed file reads back as the same key
	wslKey.Lock()
	wslKey.v, wslKey.at = "", ""
	wslKey.Unlock()
	if got := WSLKey(); got != old {
		t.Fatalf("the sealed wsl-key read back as %q, want %q", got, old)
	}
}
