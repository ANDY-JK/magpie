package catalog

import (
	"path/filepath"
	"testing"
)

// named is what the baseline below names the folder, kept so the call and
// its allocation stay in the measured code.
var named string

// A provider's list file is named once, not on each read of the list: a
// look at the providers reads it for every model.
func TestLivePathNamedOnce(t *testing.T) {
	if got, want := LivePath("openai"), filepath.Join(filepath.Dir(CachePath()), "models", "openai.json"); got != want {
		t.Fatalf("LivePath = %q, want %q", got, want)
	}
	// Naming the file is the folder read plus the directory name, both of
	// which allocate however the runtime does it; naming it with a join
	// done again adds filepath.Join's allocations on top. Compared against
	// the same naming without the join cache, not a fixed count: the
	// folder read's own cost moves with the Go runtime.
	base := func() { named = filepath.Dir(CachePath()) }
	base()
	if n, b := testing.AllocsPerRun(20, func() { LivePath("openai") }), testing.AllocsPerRun(20, base); n > b {
		t.Errorf("LivePath with the folders unchanged: %.0f allocations, naming the folder alone is %.0f: the file is named on every read", n, b)
	}
}
