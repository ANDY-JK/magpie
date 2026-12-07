package usage

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/probelog"
)

// A vendor's refusal that echoes the key it refused is kept and exported
// without it: the record written to usage.jsonl (a probe's too) and the
// CSV's error column.
func TestLogAndCSVKeepTheKeyOut(t *testing.T) {
	reportedHome(t)
	key := "sk-live-1234567890abcdef"
	said := `{"error":{"message":"Incorrect API key provided: ` + key + `"}}`
	Append(Record{Time: time.Now(), Agent: "relay", Provider: "relay", Model: "m", Status: 401, Error: said})
	probelog.Sink(probelog.Row{Time: time.Now(), Kind: probelog.KindTest, Provider: "relay", Host: "relay.example",
		Endpoint: "/v1/chat/completions", Status: 401, Error: said})
	Flush()
	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), key) {
		t.Errorf("usage.jsonl says the key: %s", b)
	}
	var csv bytes.Buffer
	if err := WriteCSV(&csv, []Row{{Record: Record{Time: time.Now(), Agent: "relay", Provider: "relay", Model: "m", Status: 401, Error: said}}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(csv.String(), key) {
		t.Errorf("the CSV says the key: %s", csv.String())
	}
}
