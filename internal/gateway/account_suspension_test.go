package gateway

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// scnet's 431 "Account Suspension" is the vendor suspending one account,
// not a refusal of the request: zcode's group/never-stuck ended on 2026-11-28
// with retryable=false, the group's next members never asked. It is the
// same class as WorkBuddy's 11140: the group asks the next member and the
// suspended key rests as restricted for a day, and quotaHeld answers from
// the rest until someone lifts it at the vendor.
func TestAccountSuspensionFailsOverAndRestsRestricted(t *testing.T) {
	said := "超算互联网: Account Suspension (request_id: 906822305d9418a6-20261128193107194)"
	body := []byte(`{"error":{"message":"` + said + `","type":"invalid_request_error"}}`)
	if got := failure(http.StatusUnavailableForLegalReasons, body); got != failRestricted {
		t.Errorf("failure = %q, want %q", got, failRestricted)
	}
	if !retryable(http.StatusUnavailableForLegalReasons, body) {
		t.Error("a suspended account is not retryable: the next member is never asked")
	}
	// the value the trace and the Routing page say
	if rest := New().restAfterMarked(candidate{p: provider.Provider{ID: "s", Key: "k", Name: "scnet"}, model: "m", rest: "s"}, http.StatusUnavailableForLegalReasons, nil, body, false); rest.Why != failRestricted || rest.By != "restricted" || !rest.Until.After(time.Now().Add(23*time.Hour)) {
		t.Errorf("rest = %+v, want restricted for a day", rest)
	}

	fresh(t)
	a := &scripted{replies: []reply{{http.StatusUnavailableForLegalReasons, "application/json", string(body)}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "Top", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, response := postAs(t, s, "", `{"model":"group/top","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(response, "hello") || a.n != 1 || b.n != 1 {
		t.Fatalf("group: %d %s (a %d, b %d)", code, response, a.n, b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 || r.Tries[0].Fail != failRestricted || r.Tries[0].Rest == nil || r.Tries[0].Rest.Why != failRestricted {
		t.Fatalf("tries %+v", r.Tries)
	}
}
