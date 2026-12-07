package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// caps.json from before the probe's answer was scrubbed may keep the key
// a vendor echoed in the model's self-report: it is washed when the file
// is read — a relay's own shapeless key included, from the provider it
// belongs to — and written back, so the key doesn't stay on the disk and
// neither the Doctor nor the picked record shows it.
func TestOldCapsIdentityScrubbedOnRead(t *testing.T) {
	fresh(t)
	resetCapProbes()
	t.Cleanup(resetCapProbes)
	const key = "relaykey0123456789abcdef"
	if err := provider.Save(provider.Provider{ID: "p", Name: "P", Chat: "https://p.example.invalid/v1", Key: key}); err != nil {
		t.Fatal(err)
	}
	body := `{"records":{"p\u0000m":{"at":"2026-12-01T00:00:00Z","ok":true,"identity":"I am ` + key + `"}}}`
	if err := os.MkdirAll(filepath.Dir(capProbePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(capProbePath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	// a fresh process's first look at the file
	capProbesLoaded.Lock()
	capProbesLoaded.from = map[string]bool{}
	capProbesLoaded.Unlock()
	loadCapProbes()
	at, ok := CapProbeOf("p").Models["m"]
	if !ok {
		t.Fatal("the record didn't read")
	}
	if strings.Contains(at.Identity, key) {
		t.Fatalf("the old identity kept the key: %q", at.Identity)
	}
	if !strings.Contains(at.Identity, "[REDACTED") {
		t.Fatalf("the old identity isn't scrubbed: %q", at.Identity)
	}
	// the washed record is written back, not only shown washed until the
	// next probe happens to finish
	onDisk, err := os.ReadFile(capProbePath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), key) {
		t.Fatalf("the key is still in caps.json: %s", onDisk)
	}
	if !strings.Contains(string(onDisk), "REDACTED") {
		t.Fatalf("caps.json wasn't written back washed: %s", onDisk)
	}
}
