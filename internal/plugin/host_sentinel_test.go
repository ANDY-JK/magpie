package plugin

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// The local plugin host's own failures carry their sentinel to whoever reads
// them: the gateway tells the host's failure by errors.Is, not by the words
// the host happened to use, so a reworded message must not read as a vendor's
// or an account's (scenario-5).
func TestHostQuitKeepsItsSentinel(t *testing.T) {
	f := newFakeHost(t)
	_, c := f.begin(t, true)
	errs := make(chan error, 1)
	go func() {
		_, _, err := c.headRead(context.Background())
		errs <- err
	}()
	time.Sleep(20 * time.Millisecond)
	_ = f.pw.CloseWithError(io.EOF) // the child's stdout ends: it quit
	select {
	case err := <-errs:
		if !errors.Is(err, ErrHostQuit) {
			t.Fatalf("the host quitting gave %q, not ErrHostQuit", err)
		}
		// the words stay for the text fallback and a report
		if !strings.Contains(err.Error(), "plugin host quit") {
			t.Fatalf("the host's own words are gone: %q", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the host quitting didn't end the wait for a head")
	}
}

// failingWriter is a child whose pipe fails every write, as a host that died
// between the reader and the write.
type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }
func (w failingWriter) Close() error              { return nil }

// A write to the host that fails is the host's failure too: the caller hears
// ErrHostQuit with the write's own error and words kept.
func TestHostWriteFailureKeepsItsSentinel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	broken := errors.New("broken pipe")
	h := &host{
		in:     failingWriter{err: broken},
		calls:  map[int64]*call{},
		dead:   make(chan struct{}),
		out:    make(chan writeReq, 1),
		ctx:    ctx,
		cancel: cancel,
	}
	go h.writerLoop()
	done := make(chan error, 1)
	h.out <- writeReq{b: []byte("{}\n"), done: done}
	select {
	case err := <-done:
		if !errors.Is(err, ErrHostQuit) || !errors.Is(err, broken) {
			t.Fatalf("a failed write gave %q, not ErrHostQuit over the write's error", err)
		}
		if !strings.Contains(err.Error(), "writing to the plugin host") {
			t.Fatalf("the write's words are gone: %q", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the failed write wasn't answered")
	}
}
