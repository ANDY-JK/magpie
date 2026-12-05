package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// OrcaTerm ends a turn whose model wrote its tool call as text where the
// request offered no tools: the call can't be run and is not the answer
// (opencode-orcaterm-auth, TEXT_CALL). Its stable mark is the error's
// code, "text_tool_call". Read as failOther it ended a ZCode turn as
// non-retryable; it is a cut like trae's and qoder's, so magpie asks again
// once and nobody rests (#2873).
const orcaSaid = "OrcaTerm: the model wrote a tool call as text; OrcaTerm was sent no tools, so it can't be run, and it is not sent on as the answer"

var orcaStream = sse(
	`data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
	`data: {"error":{"message":"`+orcaSaid+`","type":"api_error","code":"text_tool_call"}}`,
	`data: [DONE]`)

// The error is a cut in both shapes a plugin sends it: a 502 body, and a
// 200 stream carrying an error event. The code alone is enough; the wording
// without a code is too. Trae's "can't be read" is not a cut.
func TestOrcaTermTextCallIsACut(t *testing.T) {
	for _, x := range []struct {
		name string
		body string
	}{
		{"502 with code", `{"error":{"message":"` + orcaSaid + `","type":"api_error","code":"text_tool_call"}}`},
		{"502 message only", `{"error":{"message":"` + orcaSaid + `","type":"api_error"}}`},
		{"200 stream with code", `data: {"error":{"message":"` + orcaSaid + `","type":"api_error","code":"text_tool_call"}}`},
	} {
		status := 502
		if strings.HasPrefix(x.body, "data:") {
			status = 200
		}
		if got := failure(status, []byte(x.body)); got != failCut {
			t.Errorf("%s: failure(%d) = %s, want %s", x.name, status, got, failCut)
		}
	}
	if got := failure(502, []byte(`{"error":{"message":"Trae CN: the model's tool call, written as text, can't be read; it is not sent on as the answer","type":"api_error"}}`)); got != failOther {
		t.Errorf("an unreadable call is the model's doing, want %s, got %s", failOther, got)
	}
	if got := failure(502, []byte(`{"error":{"message":"upstream connect error","type":"api_error"}}`)); got != failOther {
		t.Errorf("an ordinary 502 is not a cut, want %s, got %s", failOther, got)
	}
}

// A plugin account whose reply becomes a text call is asked again on the
// same account once, then the next member answers; nobody rests.
func TestOrcaTermTextCallIsRetriedNotRested(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{
		{200, "text/event-stream", orcaStream},
		{200, "text/event-stream", chatStreamSaid("from a")},
	}}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from a") || strings.Contains(body, "from b") || a.n != 2 || b.n != 0 {
		t.Fatalf("%d %s (a %d, b %d)", code, body, a.n, b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 || r.Tries[0].Fail != failCut || r.Tries[0].Rest != nil || r.Tries[1].Status != 200 {
		t.Fatalf("tries: %+v", r.Tries)
	}
	if s.resting("a") || s.resting("b") || len(routed.failures) != 0 {
		t.Fatalf("a cut is nobody's fault: a resting %v, b %v, failures %v", s.resting("a"), s.resting("b"), routed.failures)
	}
}

// The cut event reaches a client that judges by the text alone with what it
// must know: that the request may be asked again.
func TestOrcaTermTextCallSaysItMayBeRetried(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", orcaStream}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	code, body := postAs(t, s, "", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if !strings.Contains(body, "(502: you can retry your request)") {
		t.Fatalf("the cut event says no retry: %s", body)
	}
	if !strings.Contains(body, orcaSaid) {
		t.Errorf("the plugin's words left out: %s", body)
	}
	// Every terminal error path says the same, not only cutHints' relay
	// filter: a pinned account has no next member, and ZCode judges
	// retriability by this text alone.
	if got := saysPassing(http.StatusOK, orcaSaid); !strings.Contains(got, "502: you can retry your request") {
		t.Errorf("saysPassing(200, cut) = %q, want the retry hint", got)
	}

	// The single-member case: the held stream is released with no next
	// member to try, and the agent still gets the hint in the body.
	fresh(t)
	b := &scripted{replies: []reply{{200, "text/event-stream", orcaStream}}}
	scriptedOn(t, "b", provider.Chat, b)
	s2 := New()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"b/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	s2.Handler().ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "502: you can retry your request") {
		t.Errorf("single-member cut reached the agent without the hint: %s", rec.Body.String())
	}
}

// A 502 JSON body is error shaped and never passes through cutHints' SSE
// filter. The terminal error writer is the last chance to tell ZCode the
// turn may be asked again: it judges retriability by this text alone.
func TestOrcaTermJSONErrorSaysItMayBeRetried(t *testing.T) {
	fresh(t)
	body := `{"error":{"message":"` + orcaSaid + `","type":"api_error","code":"text_tool_call"}}`
	a := &scripted{replies: []reply{{502, "application/json", body}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`))
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), "502: you can retry your request") {
		t.Fatalf("cut error reached the agent without the hint: %d %s", rec.Code, rec.Body.String())
	}
}

// A client on Anthropic's protocol (ZCode) reads the error event after the
// gateway has translated the plugin's Chat reply: the hint has to be in the
// encoded event too, not only in the Chat passthrough. This is the path
// that still ended ZCode turns on the bare words (2026-12-03 20:05).
func TestOrcaTermCutSaysRetryOnAnthropic(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", orcaStream}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"a/m","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("anthropic-version", "2023-06-01")
	s.Handler().ServeHTTP(rec, req)
	if body := rec.Body.String(); !strings.Contains(body, "502: you can retry your request") {
		t.Fatalf("Anthropic client got no retry hint: %.600s", body)
	}
}
