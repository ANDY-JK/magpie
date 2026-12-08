package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// rescueAnswerOn saves provider id with model m2 at a server that answers, so a
// rescue has a model the failed group never named.
func rescueAnswerOn(t *testing.T, id, model string) *scripted {
	t.Helper()
	up := httptest.NewServer(nil)
	t.Cleanup(up.Close)
	s := &scripted{replies: []reply{{200, "text/event-stream", sse(
		`data: {"id":"x","model":"`+model+`","choices":[{"index":0,"delta":{"content":"from `+id+`"},"finish_reason":"stop"}]}`,
		`data: {"id":"x","model":"`+model+`","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`,
	)}}}
	up.Config.Handler = s
	if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Models: []string{model}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	return s
}

// A group whose every member failed is not the agent's dead end: the models
// the user has outside the group are asked once, so the task goes on.
func TestGroupAsksAnotherModelWhenEveryMemberFailed(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{403, "application/json", `{"error":{"message":"Croli: User has been banned"}}`}}}
	scriptedOn(t, "a", provider.Chat, a)
	if err := provider.SaveGroup(provider.Group{Name: "g", Members: []string{"a/m"}, Routing: provider.Ordered, Rescue: true}); err != nil {
		t.Fatal(err)
	}
	b := rescueAnswerOn(t, "b", "m2")

	s := New()
	code, body := sendTo(s, "/v1/chat/completions", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from b") || b.n != 1 {
		t.Fatalf("the task did not go on: %d %s (b asked %d times)", code, body, b.n)
	}
}

// A model the agent named itself is not swapped for another: it asked for
// that provider's model, and a rescue would answer with something else.
func TestPinnedModelIsNotRescued(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{403, "application/json", `{"error":{"message":"Croli: User has been banned"}}`}}}
	scriptedOn(t, "a", provider.Chat, a)
	b := rescueAnswerOn(t, "b", "m2")

	s := New()
	code, _ := sendTo(s, "/v1/chat/completions", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code == 200 || b.n != 0 {
		t.Fatalf("a pinned model was answered by another: %d, b asked %d times", code, b.n)
	}
}
