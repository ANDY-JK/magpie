package plugin

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stuckWaits shortens how long the host waits on one plugin's load and on
// one provider's model list, for the test.
func stuckWaits(t *testing.T) {
	t.Helper()
	load, list := pluginLoadWait, pluginListWait
	pluginLoadWait, pluginListWait = 2*time.Second, 2*time.Second
	t.Cleanup(func() { pluginLoadWait, pluginListWait = load, list })
}

// addStuck adds the stuck plugin ahead of the fake one, so the host meets
// it first, as a plugin earlier in the user's list.
func addStuck(t *testing.T, ctx context.Context) {
	t.Helper()
	for _, p := range []string{"testdata/stuck/index.js", "testdata/fake/index.js"} {
		abs, _ := filepath.Abs(p)
		if _, err := Add(ctx, abs); err != nil {
			t.Fatal(err)
		}
	}
}

// A plugin whose load never finishes, as one whose sign-in is refused and
// tried again, holds up none of the plugins after it: they load and are
// listed, and it is told as not loaded, saying why (shualaitianduai on
// Discord). Before, the host loaded the plugins one after another and
// answered init only when all were in, so every plugin waited until
// magpie's two-minute deadline failed the whole host.
func TestStuckPluginLoadHoldsNoOther(t *testing.T) {
	sandbox(t)
	stuckWaits(t)
	t.Setenv("STUCK_LOAD", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	addStuck(t, ctx)

	ls, err := Plugins(ctx)
	if err != nil || len(ls) != 2 {
		t.Fatalf("Plugins = %+v, %v", ls, err)
	}
	for _, l := range ls {
		stuck := strings.Contains(l.Spec, "stuck")
		if stuck && !strings.Contains(l.Error, "didn't finish") {
			t.Errorf("the stuck plugin says %q, not that it didn't finish loading", l.Error)
		}
		if !stuck && l.Error != "" {
			t.Errorf("the plugin after the stuck one didn't load: %s", l.Error)
		}
	}
	ps, err := Providers(ctx)
	if err != nil || len(ps) != 1 || ps[0].ID != "fakeco" || len(ps[0].Models) == 0 {
		t.Fatalf("Providers = %+v, %v; want fakeco with its models", ps, err)
	}
}

// A provider whose models hook never answers holds up no other provider's
// listing: the list comes back within the host's wait, the other provider
// with its models and the stuck one with a list error saying it gave up.
// Before, the host listed the providers one after another, and the whole
// list waited on the stuck one past refreshDeadline.
func TestStuckModelListHoldsNoOther(t *testing.T) {
	sandbox(t)
	stuckWaits(t)
	t.Setenv("STUCK_MODELS", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	addStuck(t, ctx)
	for _, id := range []string{"stuckco", "fakeco"} {
		if _, err := APIKey(ctx, id, 0, nil, "k-"+id, NewAccount); err != nil {
			t.Fatal(err)
		}
	}

	lctx, lcancel := context.WithTimeout(ctx, 15*time.Second)
	defer lcancel()
	ps, err := Providers(lctx)
	if err != nil || len(ps) != 2 {
		t.Fatalf("Providers = %+v, %v", ps, err)
	}
	for _, p := range ps {
		switch p.ID {
		case "fakeco":
			if p.FellBack || len(p.Models) == 0 {
				t.Errorf("fakeco listed fellBack=%v with %d models, %q", p.FellBack, len(p.Models), p.ListError)
			}
		case "stuckco":
			if !p.FellBack || !strings.Contains(p.ListError, "didn't finish") {
				t.Errorf("stuckco listed fellBack=%v saying %q", p.FellBack, p.ListError)
			}
		default:
			t.Errorf("listed %q", p.ID)
		}
	}
}

// A plugin stuck in synchronous work — a while(true) in its models hook, as
// a vendor CLI read or a big JSON parse is — freezes the whole host: no
// timer in the process runs, so a hung promise's own timeout never fires
// either. magpie's watchdog must give the waiting call up on its own bound:
// the caller's context is longer, and a request that waited for that would
// have held a gateway candidate for its whole timeout. The next get starts
// a fresh host, which answers once the plugin no longer blocks.
func TestStuckPluginInSynchronousWorkIsRestarted(t *testing.T) {
	tick, stall := hostTick, hostStallAfter
	hostTick, hostStallAfter = 100*time.Millisecond, time.Second
	// before sandbox, so it is put back after sandbox's Settle has ended the
	// hosts this test started (cleanups run last-in first-out)
	t.Cleanup(func() { hostTick, hostStallAfter = tick, stall })
	sandbox(t)
	stuckWaits(t)

	block := filepath.Join(t.TempDir(), "sync")
	t.Setenv("STUCK_SYNC_FILE", block)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	addStuck(t, ctx)
	h1, err := get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(block, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}

	reqCtx, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	_, err = Providers(reqCtx)
	if err == nil {
		t.Fatal("Providers answered while the plugin's event loop was blocked")
	}
	if !strings.Contains(err.Error(), "sent no line") {
		t.Fatalf("Providers failed with %q, not the stall watchdog", err)
	}
	if reqCtx.Err() != nil {
		t.Fatalf("the caller's context ended before the watchdog: %v", err)
	}
	if h1.alive() {
		t.Fatal("the stuck host is still alive")
	}

	// the next call starts a fresh host, which answers: the block is gone
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	h2, err := get(ctx)
	if err != nil {
		t.Fatalf("no host after the stuck one was killed: %v", err)
	}
	if h2 == h1 {
		t.Fatal("get gave back the killed host")
	}
	ps, err := Providers(ctx)
	if err != nil {
		t.Fatalf("the restarted host: %v", err)
	}
	if len(ps) != 2 {
		t.Fatalf("the restarted host listed %d providers, want stuckco and fakeco: %+v", len(ps), ps)
	}
	for _, p := range ps {
		if len(p.Models) == 0 {
			t.Errorf("%s listed no models after the restart", p.ID)
		}
	}
}

// A request whose plugin work blocks synchronously leaves headRead waiting
// for a head no timer in the host can produce. The watchdog must give the
// request up at its own bound (the caller's context is longer), kill the
// host, and the next request must start a new host that answers.
func TestStuckFetchHeadIsGivenUpAndHostRestarted(t *testing.T) {
	tick, stall := hostTick, hostStallAfter
	hostTick, hostStallAfter = 100*time.Millisecond, time.Second
	t.Cleanup(func() { hostTick, hostStallAfter = tick, stall })
	sandbox(t)

	block := filepath.Join(t.TempDir(), "fetch")
	t.Setenv("STUCK_SYNC_FETCH_FILE", block)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	addStuck(t, ctx)
	h1, err := get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, "stuckco", map[string]any{"type": "api", "key": "k"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(block, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := FetchRequest{
		Provider: "stuckco", Model: "stuck-1", NPM: "@ai-sdk/openai-compatible",
		URL: "https://stuck.invalid/v1/chat/completions", Method: "POST",
		Headers: map[string]string{"content-type": "application/json"},
		Body:    []byte(`{}`),
	}
	fctx, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	_, err = Fetch(fctx, req)
	if err == nil {
		t.Fatal("Fetch answered while the plugin's event loop was blocked")
	}
	if !strings.Contains(err.Error(), "sent no line") {
		t.Fatalf("Fetch failed with %q, not the stall watchdog", err)
	}
	if fctx.Err() != nil {
		t.Fatalf("headRead waited for its context, not the watchdog: %v", err)
	}
	if h1.alive() {
		t.Fatal("the stuck host is still alive")
	}

	// the next request starts a fresh host, which answers (the block is gone)
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	h2, err := get(ctx)
	if err != nil {
		t.Fatalf("no host after the stuck one was killed: %v", err)
	}
	if h2 == h1 {
		t.Fatal("get gave back the killed host")
	}
	res, err := Fetch(ctx, req)
	if err != nil {
		t.Fatalf("the restarted host's fetch: %v", err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("the restarted host answered %d", res.StatusCode)
	}
}

// A call that waits on a slow vendor without any line is not a stuck event
// loop: host.js ticks on, and those ticks must keep the watchdog from
// killing the host. With no tick, or a lastLine ticks do not update, the
// host is killed at hostStallAfter while the hook is still waiting.
func TestTicksKeepAQuietCallAlive(t *testing.T) {
	tick, stall := hostTick, hostStallAfter
	hostTick, hostStallAfter = 100*time.Millisecond, 2*time.Second
	// put back after sandbox's Settle ended the hosts this test started
	t.Cleanup(func() { hostTick, hostStallAfter = tick, stall })
	sandbox(t)
	t.Setenv("STUCK_QUIET_MS", "3000")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	addStuck(t, ctx)
	h, err := get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	ps, err := Providers(ctx)
	if err != nil {
		t.Fatalf("the host was killed while its plugin was quiet: %v", err)
	}
	if d := time.Since(start); d < 2500*time.Millisecond {
		t.Fatalf("Providers answered in %v, before the hook's 3s: the quiet hook didn't run", d)
	}
	if !h.alive() {
		t.Fatal("the host was replaced while its plugin was only quiet")
	}
	if len(ps) != 2 {
		t.Fatalf("the quiet host listed %d providers, want stuckco and fakeco: %+v", len(ps), ps)
	}
}
