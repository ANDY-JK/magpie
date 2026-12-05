package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A translated Chat stream that ends cleanly with no finish_reason, no
// [DONE] and no usage block lost its end: magpie asked for the usage in
// the body it built (stream_options.include_usage), so the client is told
// the reply ended short, not handed it as a whole answer.
func TestCleanEOFOnChatIsCut(t *testing.T) {
	for _, tc := range []struct {
		name, path, ask string
	}{
		{"anthropic", "/v1/messages", `{"model":"up/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"responses", "/v1/responses", `{"model":"up/m","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			half := sse("data: " + chatText("m", "half said"))
			up := &scripted{replies: []reply{{200, "text/event-stream", half}}}
			scriptedOn(t, "up", provider.Chat, up)
			s := New()
			code, body := sendTo(s, tc.path, tc.ask)
			if code != 200 || !strings.Contains(body, "ended before it was complete") {
				t.Fatalf("%d %s; want the reply told as ended short", code, body)
			}
			if !strings.Contains(body, "half said") {
				t.Fatalf("the part said before the cut is gone: %s", body)
			}
			if up.n != 1 {
				t.Fatalf("the upstream was asked %d times; a plain Chat host has no prefill to go on from", up.n)
			}
			r := s.trace.routes[len(s.trace.routes)-1]
			if len(r.Tries) != 1 || r.Tries[0].Fail == "" {
				t.Fatalf("tries: %+v; want the cut recorded as a failure", r.Tries)
			}
		})
	}
}

// A translated Chat stream that counted its usage but lost the
// finish_reason is done, not cut: the finish is filled in and the reply
// goes whole. This is the side the narrow rule keeps.
func TestCleanEOFWithUsageOnChatStaysWhole(t *testing.T) {
	fresh(t)
	done := sse(
		"data: "+chatText("m", "half said"),
		`data: {"id":"c","choices":[],"usage":{"prompt_tokens":9,"completion_tokens":4}}`)
	up := &scripted{replies: []reply{{200, "text/event-stream", done}}}
	scriptedOn(t, "up", provider.Chat, up)
	s := New()
	code, body := sendTo(s, "/v1/messages", `{"model":"up/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || strings.Contains(body, "ended before") || !strings.Contains(body, "half said") {
		t.Fatalf("%d %s; want the usage-bearing reply as whole", code, body)
	}
	if starts, stops, errs := messageStops(body); starts != 1 || stops != 1 || errs != 0 {
		t.Fatalf("message starts %d stops %d errors %d: %s", starts, stops, errs, body)
	}
}
