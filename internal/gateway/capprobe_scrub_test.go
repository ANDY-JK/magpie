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

// caps.json may hold the key a vendor echoed in the words a probe was kept
// with, not only in the model's self-report: it is washed when the file is
// read, and written back, so the key doesn't stay on the disk and the
// pickers' "Probed …: said" line never shows it.
func TestOldCapsSaidScrubbedOnRead(t *testing.T) {
	fresh(t)
	resetCapProbes()
	t.Cleanup(resetCapProbes)
	const key = "sk-proj-Hq3vX9tLm2Wc8RzK4nYp"
	// the provider is here, so its record's words are kept, washed
	if err := provider.Save(provider.Provider{ID: "p", Name: "P", Chat: "https://p.example.invalid/v1", Key: "own-key"}); err != nil {
		t.Fatal(err)
	}
	body := `{"records":{"p\u0000m":{"at":"2026-12-01T00:00:00Z","ok":false,"said":"it failed with ` + key + `"}}}`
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
	if strings.Contains(at.Said, key) {
		t.Fatalf("the old said kept the key: %q", at.Said)
	}
	if !strings.Contains(at.Said, "[REDACTED") {
		t.Fatalf("the old said isn't scrubbed: %q", at.Said)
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

// What a probe keeps is washed before it is recorded: a vendor's echo of
// the key in the words it said or in the model's self-report never reaches
// caps.json nor the pickers' probe line.
func TestCapProbeDoneScrubsSaidAndIdentity(t *testing.T) {
	fresh(t)
	resetCapProbes()
	t.Cleanup(resetCapProbes)
	const key = "sk-proj-Hq3vX9tLm2Wc8RzK4nYp"
	capProbesDone(capProbeKey{"p", "m"}, false, "it failed with "+key, "I am "+key)
	at, ok := CapProbeOf("p").Models["m"]
	if !ok {
		t.Fatal("the record wasn't kept")
	}
	if strings.Contains(at.Said, key) || strings.Contains(at.Identity, key) {
		t.Fatalf("the record kept the key: %+v", at)
	}
	if !strings.Contains(at.Said, "[REDACTED") || !strings.Contains(at.Identity, "[REDACTED") {
		t.Fatalf("the record isn't scrubbed: %+v", at)
	}
	onDisk, err := os.ReadFile(capProbePath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), key) {
		t.Fatalf("the key is in caps.json: %s", onDisk)
	}
}

// A caps.json from before the probe's answer was scrubbed may hold the key
// of a provider the user has since deleted: the key is of no shape a rule
// knows, and of no provider here to wash it against, so what the record
// holds can't be vouched for and goes. The record's timing stays, so the
// ladder and the backoff go on.
func TestOldCapsOfAGoneProviderDropped(t *testing.T) {
	fresh(t)
	resetCapProbes()
	t.Cleanup(resetCapProbes)
	const key = "relaykey0123456789abcdef"
	// the provider is not in providers.json: the user deleted it
	body := `{"records":{"gone\u0000m":{"at":"2026-12-01T00:00:00Z","ok":true,"identity":"I am ` + key + `","said":"it said ` + key + `"}}}`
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
	at, ok := CapProbeOf("gone").Models["m"]
	if !ok {
		t.Fatal("the record didn't read")
	}
	if at.Identity != "" || at.Said != "" {
		t.Fatalf("the words of a gone provider were kept: %+v", at)
	}
	// the file is written back without them, so the key doesn't stay on it
	onDisk, err := os.ReadFile(capProbePath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(onDisk), key) {
		t.Fatalf("the key is still in caps.json: %s", onDisk)
	}
}
