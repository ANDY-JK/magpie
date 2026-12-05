package tui

import "testing"

// The terminal's end stops the gateway it served and its requests first,
// then ends the plugin host those requests used: ending the host under a
// request still finishing would cut it.
func TestEndingEndsThePluginHost(t *testing.T) {
	prev := endPluginHost
	t.Cleanup(func() { endPluginHost = prev })
	var steps []string
	endPluginHost = func() { steps = append(steps, "plugins") }
	stop := func() { steps = append(steps, "gateway stops") }
	wait := func() { steps = append(steps, "gateway ends") }

	if note := ending(stop, wait, false, nil); note != "" {
		t.Fatalf("a terminal that served no gateway said %q", note)
	}
	want := []string{"gateway stops", "gateway ends", "plugins"}
	if len(steps) != len(want) {
		t.Fatalf("the end did %v, want %v", steps, want)
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Fatalf("the end did %v, want %v", steps, want)
		}
	}
}
