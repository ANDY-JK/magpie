package gateway

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// passingNow reads the writer's state as watch writes it.
func passingNow(h *holdWriter) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.passing
}

// heldAtMost waits for h to pass, and says whether it did by noticeHold
// plus a little: watch ticks once a second, so the release may take two.
func heldAtMost(t *testing.T, h *holdWriter) bool {
	t.Helper()
	deadline := time.Now().Add(noticeHold + 4*time.Second)
	for {
		if passingNow(h) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A stream whose first content is only its end — a Responses
// response.completed with no text, a finish marker — may still become a
// vendor notice, but only for noticeHold: when the vendor says nothing
// more, it goes through. Held without the bound, it waited for an event
// that never came, and the agent hung up on a stream it had no answer from
// (#751, TestHangUpAfterTheLastEvent).
func TestAStreamWhoseFirstContentHasNoTextIsLetGo(t *testing.T) {
	rec := httptest.NewRecorder()
	h := newHoldWriter(rec, true)
	h.alive, h.streams = &keptAlive{proto: provider.Responses}, true
	h.Header().Set("Content-Type", "text/event-stream")
	h.WriteHeader(200)
	stop := h.watch()
	stopped := false
	stopWatch := func() {
		if !stopped {
			stopped = true
			stop()
		}
	}
	defer stopWatch()
	io.WriteString(h, sse(
		`event: response.created`+"\n"+`data: {"type":"response.created","response":{}}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{}}`))
	if passingNow(h) {
		t.Fatal("the stream's end went through before a notice could follow")
	}
	if !heldAtMost(t, h) {
		t.Fatal("held past noticeHold with no next event")
	}
	stopWatch()
	if got := rec.Body.String(); !strings.Contains(got, "response.completed") {
		t.Fatalf("the reply went through without its end: %q", got)
	}
}

// The same bound for a notice's first words: what looks like one is held
// for the next event, and let through once noticeHold passes with none.
func TestANoticeHeldWithNoNextEventIsLetGo(t *testing.T) {
	rec := httptest.NewRecorder()
	h := newHoldWriter(rec, true)
	h.alive, h.streams = &keptAlive{proto: provider.Responses}, true
	h.Header().Set("Content-Type", "text/event-stream")
	h.WriteHeader(200)
	stop := h.watch()
	stopped := false
	stopWatch := func() {
		if !stopped {
			stopped = true
			stop()
		}
	}
	defer stopWatch()
	io.WriteString(h, sse(`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"系统正在"}`))
	if passingNow(h) {
		t.Fatal("a notice's first words went through before the next event")
	}
	if !heldAtMost(t, h) {
		t.Fatal("held past noticeHold with no next event")
	}
	stopWatch()
	if got := rec.Body.String(); !strings.Contains(got, "系统正在") {
		t.Fatalf("the held words were not let through: %q", got)
	}
}
