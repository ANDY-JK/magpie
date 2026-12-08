package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// NVIDIA NIM answers its content-safety refusal at 422, in these words; the
// error magpie hands on prefixes its name. The request's content is what the
// filter turned away, not the account.
const nimSafetyBody = `NVIDIA NIM: input rejected by content safety screening`

// TestNIMSafetyRefusalShapes: the phrase is a refusal, in an error object, in
// a plain body, and with the vendor's name in front; another 422 is not, and
// neither is an answer that carries the words.
func TestNIMSafetyRefusalShapes(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"NVIDIA NIM: input rejected by content safety screening"}}`,
		`{"error":{"type":"invalid_request_error","message":"input rejected by content safety screening"}}`,
		`{"message":"NVIDIA NIM: input rejected by content safety screening (request id: 20261208)"}`,
		nimSafetyBody,
	} {
		if note, ok := policyRefusal([]byte(body)); !ok || !strings.Contains(strings.ToLower(note), "content safety") {
			t.Errorf("%s: not classified as a content refusal: %q", body, note)
		}
	}
	for _, body := range []string{
		`{"error":{"message":"max_tokens: 900000 is too large"}}`,
		`{"error":{"code":"invalid_request_error","message":"messages: at least one is required"}}`,
		"the answer quoted \"input rejected by content safety screening\" and went on",
		`not json at all`,
	} {
		if note, ok := policyRefusal([]byte(body)); ok {
			t.Errorf("%s: unrelated body classified as a refusal: %q", body, note)
		}
	}
	// a path that asks retryable alone (a decision model, a drawing, a
	// video) fails over too
	if !retryable(422, []byte(`{"error":{"message":"`+nimSafetyBody+`"}}`)) {
		t.Error("a 422 content refusal is not retryable: those paths would hand it to the agent")
	}
}

// TestNIMSafetyRefusalFallsBack: a 422 content refusal asks the group's next
// member, and rests no account — the task goes on, on another provider, as a
// 400 or 403 refusal already did.
func TestNIMSafetyRefusalFallsBack(t *testing.T) {
	for _, from := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		t.Run(string(from), func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{422, "application/json", `{"error":{"message":"` + nimSafetyBody + `"}}`}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
			scriptedOn(t, "a", provider.Chat, a)
			scriptedOn(t, "b", provider.Anthropic, b)
			refusalGroup(t, "a/m", "b/m")
			path, ask := refusalErrorAsk(from)
			s := New()
			code, body := sendRefusalError(t, s, path, ask)
			if code != 200 || !strings.Contains(body, "from b") || a.n != 1 || b.n != 1 {
				t.Fatalf("status %d: %s (a %d, b %d)", code, body, a.n, b.n)
			}
			r := lastRoute(s)
			if len(r.Tries) != 2 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil || r.Tries[0].Status != refusedStatus {
				t.Fatalf("the 422 content refusal was not recorded as one, or rested the account: %+v", r.Tries)
			}
		})
	}
}
