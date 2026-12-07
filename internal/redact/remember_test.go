package redact

import (
	"strings"
	"testing"
)

// A key with no shape a rule knows is scrubbed once it is remembered: the
// provider's own key, echoed by a vendor in words that carry nothing else
// a rule can go by. A value too short to be a secret is left alone, and so
// is what was never remembered.
func TestRememberScrubsAKeyNoRuleKnows(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	key := "relay-key-9f8e7d6c5b4a"
	said := "the vendor said " + key + " was refused"
	if got := Scrub(said); !strings.Contains(got, key) {
		t.Fatalf("the key is scrubbed before it is remembered: %q", got)
	}
	Remember(key)
	if got := Scrub(said); strings.Contains(got, key) {
		t.Errorf("the remembered key is still there: %q", got)
	} else if !strings.Contains(got, "[REDACTED") {
		t.Errorf("the remembered key is not marked as scrubbed: %q", got)
	}
	Remember("short")
	if got := Scrub("short"); got != "short" {
		t.Errorf("a value shorter than minKnown was remembered: %q", got)
	}
}
