package gateway

import "testing"

// A client (ZCode) that sends its own vendor's reasoning shape beside the
// Chat field had both effort levels sent to upstream, and AMD answered 400
// "Cannot specify both reasoning_effort and reasoning.effort" — the whole
// group's turn failed. The Chat field wins; the rest of reasoning stays.
func TestOneEffortField(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"model":"m","reasoning_effort":"high","reasoning":{"effort":"high"}}`,
			`{"model":"m","reasoning":null,"reasoning_effort":"high"}`},
		{`{"model":"m","reasoning_effort":"low","reasoning":{"effort":"high","summary":"auto"}}`,
			`{"model":"m","reasoning":{"summary":"auto"},"reasoning_effort":"low"}`},
		{`{"model":"m","reasoning":{"effort":"high"}}`, `{"model":"m","reasoning":{"effort":"high"}}`},
		{`{"model":"m","reasoning_effort":"high","thinking":{"type":"enabled"}}`,
			`{"model":"m","reasoning_effort":"high","thinking":{"type":"enabled"}}`},
	} {
		if got := string(oneEffortField([]byte(c.in))); got != c.want {
			t.Errorf("in %s\ngot  %s\nwant %s", c.in, got, c.want)
		}
	}
}
