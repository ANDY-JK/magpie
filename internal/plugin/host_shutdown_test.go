package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// renewFor is how long the fake host's sign-in renewal takes once its stdin
// is closed: longer than the wait Shutdown is given, so a host killed inside
// it is seen.
const renewFor = time.Second

// The test binary stands in for Bun in TestShutdownEndsHost: started with
// MAGPIE_FAKE_HOST, it connects to the RPC channel magpie listens on,
// answers the host's init, and then waits on the channel. Mode slow ignores
// the closed channel for a while, as a plugin waiting on a vendor's reply
// keeps the host up, so the test sees Shutdown kill it. Mode quit marks that
// its channel closed, so a Shutdown that only killed the host after its wait
// is seen too. Mode renew renews a sign-in once its channel is closed, as
// host.js does, and marks it done.
func init() {
	if os.Getenv("MAGPIE_FAKE_HOST") != "1" {
		return
	}
	mode := os.Getenv("MAGPIE_FAKE_HOST_MODE")
	markPath := os.Getenv("MAGPIE_FAKE_HOST_MARK")
	mark := func(what string) {
		if markPath != "" {
			_ = os.WriteFile(markPath, []byte(what), 0o600)
		}
	}
	conn, err := net.DialTimeout("tcp", os.Getenv("MAGPIE_RPC_ADDR"), 10*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake host: the RPC channel: ", err)
		os.Exit(1)
	}
	fmt.Fprintf(conn, "%s\n", os.Getenv("MAGPIE_RPC_TOKEN"))
	in := bufio.NewScanner(conn)
	in.Buffer(make([]byte, 64<<10), 1<<20)
	out := bufio.NewWriter(os.Stdout)
	say := func(format string, a ...any) {
		fmt.Fprintf(out, format+"\n", a...)
		if err := out.Flush(); err != nil {
			os.Exit(1)
		}
	}
	for in.Scan() {
		var m struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		if m.Method == "init" {
			say(`{"id":%d,"result":{"plugins":[]}}`, m.ID)
			if mode == "renew" {
				// the renewal starts now and goes on past the closed channel:
				// the host doesn't leave in the middle of it
				say(`{"id":0,"event":"renewing","count":1}`)
			}
		}
	}
	switch mode {
	case "slow":
		time.Sleep(10 * time.Second)
	case "quit":
		mark("eof")
	case "renew":
		time.Sleep(renewFor)
		mark("renewed")
		say(`{"id":0,"event":"renewing","count":0}`)
	}
	os.Exit(0)
}

// TestShutdownEndsHost: magpie's end stops the plugin host it started. The
// RPC channel's close itself ends one answering no call — the host marks
// that it read the end, so a Shutdown that only killed it after its wait
// goes red — and one that ignores that is killed when the wait is up. Either
// way no host is current and the process is reaped, and calling Shutdown
// again, with no host up, does nothing.
func TestShutdownEndsHost(t *testing.T) {
	t.Run("a host that quits on its own", func(t *testing.T) {
		mark := filepath.Join(t.TempDir(), "eof")
		h := startFakeHost(t, "quit", "MAGPIE_FAKE_HOST_MARK="+mark)
		hostMu.Lock()
		current = h
		hostMu.Unlock()
		t.Cleanup(func() {
			hostMu.Lock()
			if current == h {
				current = nil
			}
			hostMu.Unlock()
			// a failed assertion below must not leave the child running
			if h.cmd.Process != nil {
				_ = h.cmd.Process.Kill()
			}
		})

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		Shutdown(ctx)
		cancel()

		hostMu.Lock()
		got := current
		hostMu.Unlock()
		if got != nil {
			t.Fatalf("Shutdown left a host current")
		}
		waitFor(t, "the host process to end", func() bool { return !h.alive() })
		if h.cmd.ProcessState == nil {
			t.Fatalf("the host process wasn't reaped after Shutdown")
		}
		if b, err := os.ReadFile(mark); err != nil || string(b) != "eof" {
			t.Fatalf("the host didn't end because its RPC channel closed (%v): it was killed instead", err)
		}

		Shutdown(context.Background()) // and again, with no host: no panic
	})

	t.Run("a host that ignores its stdin is killed", func(t *testing.T) {
		h := startFakeHost(t, "slow")
		hostMu.Lock()
		current = h
		hostMu.Unlock()
		t.Cleanup(func() {
			hostMu.Lock()
			if current == h {
				current = nil
			}
			hostMu.Unlock()
			if h.cmd.Process != nil {
				_ = h.cmd.Process.Kill()
			}
		})

		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		Shutdown(ctx)
		cancel()

		waitFor(t, "the host process to end", func() bool { return !h.alive() })
		if h.cmd.ProcessState == nil {
			t.Fatalf("the host process wasn't reaped after Shutdown")
		}
	})
}

// TestShutdownEndsRetiringHost: a Restart leaves a host answering its calls
// in retiring, up to retireWait (10 minutes). Magpie's end must end it too,
// or a quit leaves that process behind.
func TestShutdownEndsRetiringHost(t *testing.T) {
	h := startFakeHost(t, "slow")
	t.Cleanup(func() {
		hostMu.Lock()
		delete(retiring, h)
		hostMu.Unlock()
		if h.cmd.Process != nil {
			_ = h.cmd.Process.Kill()
		}
	})
	// a call it is still finishing: retire waits for it rather than
	// stopping the host now
	h.slots <- struct{}{}
	h.retire()
	waitFor(t, "the host to be retiring", func() bool {
		hostMu.Lock()
		defer hostMu.Unlock()
		return retiring[h]
	})

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	Shutdown(ctx)
	cancel()

	waitFor(t, "the retiring host to end", func() bool { return !h.alive() })
	Shutdown(context.Background()) // and again, while it may still be retiring: no panic
	<-h.slots
}

// TestShutdownWaitsForRenewal: a sign-in renewal under way is not cut short
// by magpie's end. The vendor has spent the old refresh token, so a host
// killed inside it leaves the account signed out; stop already waits for
// one, and Shutdown must too, even past its own wait.
func TestShutdownWaitsForRenewal(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "renewed")
	h := startFakeHost(t, "renew", "MAGPIE_FAKE_HOST_MARK="+mark)
	hostMu.Lock()
	current = h
	hostMu.Unlock()
	t.Cleanup(func() {
		hostMu.Lock()
		if current == h {
			current = nil
		}
		hostMu.Unlock()
		if h.cmd.Process != nil {
			_ = h.cmd.Process.Kill()
		}
	})
	waitFor(t, "the host to say it is renewing", func() bool { return h.renewing.Load() > 0 })

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	Shutdown(ctx)
	if elapsed := time.Since(start); elapsed < renewFor/2 {
		t.Fatalf("Shutdown ended the host after %v, inside its renewal", elapsed)
	}
	if b, err := os.ReadFile(mark); err != nil || string(b) != "renewed" {
		t.Fatalf("the renewal was cut: %v", err)
	}
	waitFor(t, "the host process to end", func() bool { return !h.alive() })
}

// startFakeHost starts a host whose Bun is this test binary in its fake host
// mode: no Bun and no plugin code runs, only the process Shutdown ends.
func startFakeHost(t *testing.T, mode string, env ...string) *host {
	t.Helper()
	storeSandbox(t)
	// a host loads a plugin: with none listed, startOn starts nothing (env-4),
	// and the process Shutdown ends this test is about would never be up
	writeList(t, `{"plugins":[{"spec":"fake-plugin"}]}`)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	orig := bunCommand
	bunCommand = func(ctx context.Context, bun, dir string, args ...string) *exec.Cmd {
		cmd := exec.Command(self)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "MAGPIE_FAKE_HOST=1", "MAGPIE_FAKE_HOST_MODE="+mode)
		cmd.Env = append(cmd.Env, env...)
		return cmd
	}
	t.Cleanup(func() { bunCommand = orig })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h, _, err := startOn(ctx, self)
	if err != nil {
		t.Fatalf("starting the fake host: %v", err)
	}
	return h
}
