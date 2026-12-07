package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// The key a vendor echoed in an error is not shown by the pages that read
// what was recorded before Append scrubbed it: an old usage.jsonl line, an
// agent's session file, another computer's shared day, or what this one
// uploads of its own.
func TestReadsKeepTheKeyOut(t *testing.T) {
	reportedHome(t)
	key := "sk-live-1234567890abcdef"
	said := "Incorrect API key provided: " + key
	line := `{"t":"` + time.Now().Format(time.RFC3339Nano) + `","agent":"relay","provider":"relay","model":"m","status":401,"err":"` + said + `"}`
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// the page's own read (Visit is what it is built on)
	var records []Record
	Visit(time.Time{}, func(r Record) { records = append(records, r) })
	if len(records) != 1 || strings.Contains(records[0].Error, key) {
		t.Fatalf("Visit kept the key: %+v", records)
	}
	page := QueryPage(All, Filter{}, 0, 50)
	for _, r := range page.Rows {
		if strings.Contains(r.Error, key) {
			t.Fatalf("the request page kept the key: %+v", r)
		}
	}
	// an agent's session file, read through LogCalls
	old := LogCalls
	LogCalls = func(time.Time) []sessions.Call {
		return []sessions.Call{{Time: time.Now(), Agent: "claude", Model: "m", ErrorText: said}}
	}
	t.Cleanup(func() { LogCalls = old })
	if rows, _, _ := Ledger(All, Filter{}); len(rows) == 0 || strings.Contains(rows[0].Error, key) {
		t.Fatalf("the ledger kept the session's key: %+v", rows)
	}
	for _, calls := range OwnDays(time.Now().Add(-time.Hour)) {
		for _, c := range calls {
			if strings.Contains(c.Error, key) {
				t.Fatalf("the shared day kept the session's key: %+v", c)
			}
		}
	}
	// another computer's shared day
	day := time.Now().Format(time.DateOnly)
	dir := filepath.Join(OthersDir(), "abcdef12")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(SharedDay{Computer: "abcdef12", Day: day, Calls: []SharedCall{{Record: Record{
		Time: time.Now(), Agent: "claude", Provider: "relay", Model: "m", Status: 401, Error: said}}}})
	if err := os.WriteFile(filepath.Join(dir, day+".json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, c := range sharedRecords(time.Time{}) {
		if c.Computer == "abcdef12" {
			seen = true
			if strings.Contains(c.Error, key) {
				t.Fatalf("a shared day kept the key: %+v", c)
			}
		}
	}
	if !seen {
		t.Fatal("the shared day wasn't read")
	}
}
