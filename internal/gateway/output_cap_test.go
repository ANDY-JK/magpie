package gateway

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// outputCapSaid is a member turning the reply's own allowance away: the
// max_tokens it was asked for is more than the model serves.
const outputCapSaid = "The model's response exceeded the output token maximum"

var outputCapBody = `{"error":{"message":"` + outputCapSaid + `","type":"invalid_request_error","code":"output_token_limit_exceeded"}}`

// An output token cap is the request's to lower, not the account being out
// of quota: its "exceeded" is not quotaWords', and it is a failOther rather
// than the 429 whose rateRest rests the account and sinks it (C4).
func TestOutputTokenCapIsNotRateLimit(t *testing.T) {
	for _, msg := range []string{
		outputCapSaid,
		outputCapBody,
		`{"error":{"message":"max_tokens: 64000 exceeds the model's 32000 output tokens"}}`,
		`{"error":{"message":"max_completion_tokens is over the model's maximum output token count"}}`,
		`{"error":{"message":"maximum number of output tokens exceeded"}}`,
		`{"error":{"message":"the reply exceeded output token limit"}}`,
	} {
		if quotaSaid(msg) {
			t.Errorf("quotaSaid(%s) = true; the output cap isn't a spent quota", msg)
		}
		if got := streamStatus(msg); got != http.StatusBadRequest {
			t.Errorf("streamStatus(%s) = %d; the output cap is a request error", msg, got)
		}
		if got := failure(200, []byte(msg)); got != failOther {
			t.Errorf("failure(200, %s) = %s; the output cap is no rate limit", msg, got)
		}
	}
	// a spent quota, a rate limit and a conversation past the window read as before
	for _, x := range []struct {
		msg    string
		status int
	}{
		{"You exceeded your current quota, please check your plan and billing details.", 402},
		{"Rate limit reached for gpt-6.1-sol in organization org-x on tokens per min (TPM): Limit 30000, Used 25000, Requested 9000. Please try again in 8s.", 429},
		{"额度已用完，请明天再试", 429},
		{contextFull, 400},
	} {
		if !quotaSaid(x.msg) && x.msg != contextFull {
			t.Errorf("quotaSaid(%s) = false; a spent quota is one", x.msg)
		}
		if got := streamStatus(x.msg); got != x.status {
			t.Errorf("streamStatus(%s) = %d, want %d", x.msg, got, x.status)
		}
	}
}

// End to end, both members of the group answer 200 with only the output cap: each is
// asked once and the agent is told its 400, where before it was a rate limit
// and the group's patience asked them both again and again (C4).
func TestOutputCapReplyIsNotAskedAgainAsRate(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	a := &scripted{replies: []reply{{200, "", outputCapBody}}}
	b := &scripted{replies: []reply{{200, "", outputCapBody}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusBadRequest || !strings.Contains(body, outputCapSaid) {
		t.Fatalf("%d %s: want the output cap as a 400", code, body)
	}
	if a.n != 1 || b.n != 1 {
		t.Fatalf("a asked %d, b %d times: want each once, not as a rate limit", a.n, b.n)
	}
	for _, tr := range lastRoute(s).Tries {
		if tr.Fail == failRate || tr.Rest != nil && tr.Rest.Why == failRate {
			t.Errorf("the output cap was rested as a rate limit: %+v", tr)
		}
	}
}
