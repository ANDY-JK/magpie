package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// TestAllOffNoHost: a plugins.json that keeps its entries after every
// plugin was turned off, or holds only a plugin that runs in magpie (a
// page), starts no Bun host: Warm does nothing, Cached starts no providers
// refresh, and startOn says there is nothing to load. Before, every magpie
// start kept an idle Bun process of about 150MB after the user turned every
// plugin off (env-4).
func TestAllOffNoHost(t *testing.T) {
	page := filepath.Join(t.TempDir(), "page-only")
	if err := os.MkdirAll(page, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(page, "package.json"), []byte(`{"name":"page-only","version":"0.0.1","magpie":{"page":{"title":"Page","file":"index.html"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(page, "index.html"), []byte("<!doctype html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, list string }{
		{"every plugin off", `{"plugins":[{"spec":"@magpie-community/opencode-zed-auth@latest","off":true},{"spec":"@magpie-community/opencode-qoder-auth@latest","off":true}]}`},
		{"only a page runs in magpie", fmt.Sprintf(`{"plugins":[{"spec":%q}]}`, page)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storeSandbox(t)
			writeList(t, tc.list)
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			// Bun is at hand, so only not starting keeps Warm from starting a
			// host; bunCommand is stubbed so a start is counted, never run.
			t.Setenv("MAGPIE_BUN", self)
			missing := filepath.Join(t.TempDir(), "bun-must-not-start")
			var starts atomic.Int32
			orig := bunCommand
			bunCommand = func(ctx context.Context, bun, dir string, args ...string) *exec.Cmd {
				starts.Add(1)
				return exec.Command(missing)
			}
			t.Cleanup(func() { bunCommand = orig })

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := Warm(ctx); err != nil {
				t.Fatalf("Warm: %v", err)
			}
			if Running() {
				t.Fatal("a host is up with no plugin that runs in it")
			}
			if _, _, err := startOn(ctx, self); !errors.Is(err, errNoPlugins) {
				t.Fatalf("startOn = %v, want errNoPlugins", err)
			}
			// a listing of no plugins is empty, not a failure
			if ps, err := Providers(ctx); err != nil || len(ps) != 0 {
				t.Fatalf("Providers = %+v, %v with no plugin that runs in the host", ps, err)
			}
			if ls, err := Plugins(ctx); err != nil || len(ls) != 0 {
				t.Fatalf("Plugins = %+v, %v with no plugin that runs in the host", ls, err)
			}
			if n := starts.Load(); n != 0 {
				t.Fatalf("Bun was started %d time(s) with no plugin that runs in it", n)
			}

			// Cached starts no providers refresh either: it would ask through
			// the host, which starts one.
			UseCached(nil)
			origRefresh := refreshProviders
			var asked atomic.Int32
			refreshProviders = func(context.Context, uint64) error {
				asked.Add(1)
				return nil
			}
			t.Cleanup(func() { refreshProviders = origRefresh })
			Cached()
			provMu.Lock()
			busy, tried := provBusy, provTried
			provMu.Unlock()
			if busy || tried {
				t.Fatal("Cached started a providers refresh with no plugin that runs in the host")
			}
			refreshing.Wait()
			if n := asked.Load(); n != 0 {
				t.Fatalf("Cached asked the plugins for providers %d time(s) with no plugin that runs in the host", n)
			}
		})
	}
}
