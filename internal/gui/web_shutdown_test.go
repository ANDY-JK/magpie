package gui

import (
	"net/http"
	"testing"
)

// magpie web's page quitting ends the plugin host this process started:
// before, only the desktop app did, and a web process left its host to the
// operating system's closing of its stdin instead of ending it.
func TestWebWaitEndsThePluginHost(t *testing.T) {
	prev := endPluginHost
	t.Cleanup(func() { endPluginHost = prev })
	called := 0
	endPluginHost = func() { called++ }

	w := &Web{quit: make(chan struct{}), srv: &http.Server{}}
	close(w.quit)
	if err := w.Wait(); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("Wait ended the plugin host %d times, want once", called)
	}
}
