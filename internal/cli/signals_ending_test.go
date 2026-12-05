package cli

import (
	"context"
	"testing"
)

// endOnSignal, what a signal leaves behind before magpie dies of it, ends
// the plugin host this process started: `magpie serve` and `magpie web`
// have no exit of their own on Ctrl+C or SIGTERM. This runs on every
// platform; that a signal reaches it is signals_test.go's (not Windows).
func TestEndingOnSignalEndsThePluginHost(t *testing.T) {
	oldShutdown, oldSaved := pluginShutdown, sessionsSaved
	t.Cleanup(func() { pluginShutdown, sessionsSaved = oldShutdown, oldSaved })
	saved, ended := false, false
	sessionsSaved = func() { saved = true }
	pluginShutdown = func(context.Context) { ended = true }

	endOnSignal()

	if !saved {
		t.Fatal("endOnSignal left the session index unwritten")
	}
	if !ended {
		t.Fatal("endOnSignal left the plugin host running")
	}
}
