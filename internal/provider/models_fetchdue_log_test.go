package provider

import (
	"bytes"
	"log"
	"strings"
	"testing"
	"time"
)

// A vendor may echo the key it was asked with in its refusal, and
// fetchDue's line goes to app.log: it is scrubbed as the page's text is,
// this provider's own keys made known first, so the background run leaves
// no key in the log — a relay's own shapeless one included, which no rule
// alone would find.
func TestFetchDueLogScrubsVendorEcho(t *testing.T) {
	for _, key := range []string{
		"sk-proj-Qm7vT2xLk9RbW4nZpE6sJc8YhD3", // a shape a rule knows
		"relaykey0123456789abcdef",            // no shape; only p.Key makes it known
	} {
		t.Run(key, func(t *testing.T) {
			// a list URL that can't be parsed: the fetch fails before any
			// request goes out, and Go's parse error carries the URL, and
			// so the key
			p := Provider{ID: "echo", Key: key, ModelsURL: "http://[" + key}
			var buf bytes.Buffer
			old := log.Writer()
			log.SetOutput(&buf)
			t.Cleanup(func() { log.SetOutput(old) })
			if !fetchDue([]newFetch{{p: p}}, time.Second) {
				t.Fatal("a fetch that can't be asked isn't reported failed")
			}
			out := buf.String()
			if strings.Contains(out, key) {
				t.Fatalf("the log kept the key the vendor echoed: %q", out)
			}
			if !strings.Contains(out, "missing ']' in host") {
				t.Fatalf("the failure wasn't logged at all: %q", out)
			}
		})
	}
}
