package usage

import "testing"

// The 2026-11-19 report's own case: a reseller channel that took a
// request for x-deepseek-v4.1-flash and the vendor answered as
// spark-x2.6-low (a smaller model of a different family), the Routing
// page's orange "actual spark-x2.6-low" badge. It is a swap: the relay's
// own word in front of the model is still the model asked for
// (RelayRenamed's "x-" is), but the one that answered is another model
// outright, no exemption touching it. Pinned so a later change to a
// normalizing or an exemption doesn't read this case as the same model.
func TestSwappedRelayAskedDeepSeekAnsweredSpark(t *testing.T) {
	if !Swapped("x-deepseek-v4.1-flash", "spark-x2.6-low") {
		t.Fatal("the relay asked x-deepseek-v4.1-flash, the vendor answered spark-x2.6-low: another model, not a spelling")
	}
	// the exemption is only on the asked-for side: the relay's word with
	// the model it stands for answered is the model asked for
	for _, c := range [][2]string{
		{"x-deepseek-v4.1-flash", "deepseek-v4.1-flash"},
		{"x-deepseek-v4.1-flash", "deepseek-v4-1-flash"},
	} {
		if Swapped(c[0], c[1]) {
			t.Errorf("%s answered as %s is the model asked for", c[0], c[1])
		}
	}
	// and another model behind the relay's word, whatever the family, is
	// still a swap
	for _, c := range [][2]string{
		{"x-deepseek-v4.1-flash", "deepseek-v4-flash"},
		{"x-gpt-5", "gpt-5-mini"},
		{"spark-x2.6-low", "spark-x2.6-high"},
	} {
		if !Swapped(c[0], c[1]) {
			t.Errorf("%s answered as %s is another model", c[0], c[1])
		}
	}
}
