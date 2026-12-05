package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A program a plugin starts with $ reads the host's stdin, as a vendor's
// login CLI does. It must not read magpie's messages: the host's stdin is
// the null device, and the RPC channel is a loopback socket the program did
// not inherit, with its token taken out of the environment before any
// plugin loads (the report's plugin-1). Started through magpie, the read
// ends at once with nothing.
func TestPluginChildReadsNoHostRPC(t *testing.T) {
	sandbox(t)
	probe := filepath.Join(t.TempDir(), "stdin.json")
	t.Setenv("STDIN_PROBE_FILE", probe)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	abs, _ := filepath.Abs("testdata/stdinprobe")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := Plugins(ctx); err != nil {
		t.Fatalf("Plugins: %v", err)
	}
	b, err := os.ReadFile(probe)
	if err != nil {
		t.Fatalf("the plugin's program left no report: %v", err)
	}
	var got struct {
		EOF   bool `json:"eof"`
		RPC   bool `json:"rpc"`
		Len   int  `json:"len"`
		Token bool `json:"token"`
		Addr  bool `json:"addr"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("the program's report %q: %v", b, err)
	}
	if !got.EOF || got.RPC || got.Len != 0 {
		t.Fatalf("a program the plugin started read the host's stdin: %+v", got)
	}
	if got.Token || got.Addr {
		t.Fatalf("the RPC address or token reached a program the plugin started: %+v", got)
	}
}
