package gateway

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// modality415 is Numes turning a request away over its modalities, served as
// 415 Unsupported Media Type rather than 400.
const modality415 = "Numes: request requires unsupported input or output modalities; change the input or requested output modalities"

// A member's refusal of the request itself — its shape, its modalities, a
// custom tool it can't take — is another member's to answer at any 4xx
// status: the status a relay picks is the relay's, not the request's (C3).
func TestRetryableRequestRefusalsAtAny4xx(t *testing.T) {
	for _, x := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"modality at 400", 400, modality415, true},
		{"modality at 415", 415, modality415, true},
		{"custom tool at 400", 400, `{"error":{"message":"Unsupported custom tool: 'exec'. Only 'apply_patch' is supported."}}`, true},
		{"custom tool at 415", 415, `{"error":{"message":"Unsupported custom tool: 'exec'. Only 'apply_patch' is supported."}}`, true},
		{"custom tool at 409", 409, `{"error":{"message":"Invalid tool type: 'custom'"}}`, true},
		{"shape at 409", 409, `{"error":{"message":"Unknown parameter: 'input_audio'."}}`, true},
		{"unserved model at 415", 415, `{"error":{"message":"model \"gpt-6-sol\" is not accessible via the /chat/completions endpoint"}}`, true},
		{"region at 421", 421, `{"error":{"message":"User location is not supported for the API use."}}`, true},
		{"reasoning back at 415", 415, beamReasoning400, true},
		{"message cap at 413", 413, `Capy: messages 最多 200 条`, true},
		{"upstream failed at 409", 409, `sub2api: Upstream request failed`, true},
		{"context too long at 422", 422, `{"error":{"message":"` + contextFull + `"}}`, false},
		{"plain unsupported media type", 415, "Unsupported Media Type", false},
		{"plain method not allowed", 405, "Method Not Allowed", false},
		{"bad body at 400", 400, `{"error":{"message":"invalid json in messages"}}`, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			if got := retryable(x.status, []byte(x.body)); got != x.want {
				t.Errorf("retryable(%d, %s) = %v, want %v", x.status, x.body, got, x.want)
			}
		})
	}
}

// The same at the group: A answers 415 over the request's modalities, so B
// is asked and answers it (C3). Before, the 415 reached the agent with A
// tried alone.
func TestRequestRefusalAtUnsupportedMediaTypeFailsOver(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	a := &scripted{replies: []reply{{415, "", modality415}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusOK || !strings.Contains(body, "hello") || a.n != 1 || b.n != 1 {
		t.Fatalf("%d %s (a %d, b %d): want B's answer", code, body, a.n, b.n)
	}
	route := lastRoute(s)
	if len(route.Tries) != 2 || route.Tries[0].Status != http.StatusUnsupportedMediaType || route.Tries[0].Fail == "" {
		t.Fatalf("the 415's try: %+v, want it failed over to B", route.Tries)
	}
}
