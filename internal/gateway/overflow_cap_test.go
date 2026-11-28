package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A relay's own cap on one request's input is a refusal over the input's
// size, like a model's window: the next member of a group, another vendor,
// may hold it (#2445, worksyang: B.ai's "Input token exceed the limit" on a
// 380K request, under the model's 1M window, failed the whole group, its
// other three members never asked). It goes the way an overflow goes
// (#700): the next member with room is asked, nobody rests, and another
// account of the same model isn't. A request the vendor can't read still
// isn't asked of anyone else, nor is a rate limit worded with input tokens
// taken for one.
func TestRelayInputCapGoesToTheNextMember(t *testing.T) {
	// the vendor's words as the reporter's routing log has them, after
	// magpie's "B.ai: "; the JSON around them is not the reporter's
	const capped = "Input token exceed the limit (request id: 2026…)"
	if !tooLong(400, "B.ai: "+capped) {
		t.Errorf("%q isn't taken for a request too long", capped)
	}
	if !overflowed(400, []byte(`{"error":{"message":"`+capped+`","type":"invalid_request_error"}}`)) {
		t.Errorf("%q in an error body isn't an overflow", capped)
	}
	for _, msg := range []string{
		"Input token exceed the limit per minute",
		"Input tokens exceeded the limit, please wait",
		"input tokens exceed the TPM limit",
	} {
		if tooLong(400, msg) {
			t.Errorf("a rate limit %q taken for a request too long", msg)
		}
	}

	fresh(t)
	a := &scripted{replies: []reply{{400, "", `{"error":{"message":"` + capped + `"}}`}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "Top", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/top","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || a.n != 1 || b.n != 1 {
		t.Fatalf("capped: %d %s (a %d, b %d)", code, body, a.n, b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 || r.Tries[0].Status != 400 || r.Tries[0].Fail != failOverflow || r.Tries[0].Rest != nil || r.Tries[1].Rest != nil {
		t.Fatalf("tries %+v", r.Tries)
	}

	// a plain bad request is as bad at the next member: not asked. The
	// overflow above left this conversation's memory of a's refusal
	// behind, and #3453's learning would put a behind b before either is
	// asked; this phase is about how a plain 400 is classed, so the
	// memory starts empty
	overflowLearned.Lock()
	overflowLearned.m = map[string]map[string]refusedLong{}
	overflowLearned.Unlock()
	bad := `{"error":{"message":"Invalid parameter: messages","type":"invalid_request_error"}}`
	a.replies, a.n, b.n = []reply{{400, "", bad}}, 0, 0
	code, body = postAs(t, s, "", `{"model":"group/top","messages":[{"role":"user","content":"hi"}]}`)
	if code != 400 || !strings.Contains(body, "Invalid parameter") || a.n != 1 || b.n != 0 {
		t.Fatalf("bad request: %d %s (a %d, b %d)", code, body, a.n, b.n)
	}
}

// #4420 (MYCF711 on Discord): a group member's 400 "内容太长了，请精简输入
// 或开启新对话", past ~730K on a model it declares at 1M, names the input
// rather than the context. It was filed as a failure that rested the
// member, and the group's other members were never asked. It goes the way
// an overflow goes: the next member is asked and nobody rests, in the
// vendor's words and \u-escaped alike.
func TestChineseInputTooLongGoesToTheNextMember(t *testing.T) {
	for _, said := range []string{
		`{"error":{"message":"内容太长了，请精简输入或开启新对话","type":"invalid_request_error"}}`,
		`{"error":{"message":"内容太长了，请精简输入或开启新对话"}}`,
	} {
		fresh(t)
		a := &scripted{replies: []reply{{400, "", said}}}
		b := &scripted{replies: []reply{{200, "", chatOK}}}
		scriptedOn(t, "a", provider.Chat, a)
		scriptedOn(t, "b", provider.Chat, b)
		if err := provider.SaveGroup(provider.Group{Name: "Top", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
		s := New()
		code, body := postAs(t, s, "", `{"model":"group/top","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(body, "hello") || a.n != 1 || b.n != 1 {
			t.Fatalf("%s: %d %s (a %d, b %d)", said, code, body, a.n, b.n)
		}
		r := s.trace.routes[len(s.trace.routes)-1]
		if len(r.Tries) != 2 || r.Tries[0].Fail != failOverflow || r.Tries[0].Rest != nil || r.Tries[1].Rest != nil {
			t.Fatalf("%s: tries %+v", said, r.Tries)
		}
	}
}

// relaymoor's free tier caps one request's context under the model's own
// window: zcode's group/never-stuck got 400 "Free tier context limit is
// 272K. Shorten your prompt or upgrade to Plus / Pro.（请求编号：…）" and the
// turn ended there, the group's next member never asked over 932K tokens
// of history. The tier is the relay's, as B.ai's input cap is (#2445): a
// paid tier of the same relay, or another member, may hold the request,
// so it goes the way an overflow goes — the next member with room is
// asked, nobody rests, another account of the same model isn't. Alone,
// the agent is told context_length_exceeded, so it compacts, rather than
// the relay's upsell as a plain invalid request.
func TestTierContextCapGoesToTheNextMember(t *testing.T) {
	const tier = "relaymoor: Free tier context limit is 272K. Shorten your prompt or upgrade to Plus / Pro.（请求编号：3b03f8270ec8）"
	for _, body := range []string{
		`{"error":{"message":"` + tier + `","type":"invalid_request_error"}}`,
		"relaymoor: context limit is 400K. Shorten your prompt.",
		`{"error":{"message":"relaymoor: Free tier context limit is 272K. Shorten your prompt or upgrade to Plus / Pro. (\u8bf7\u6c42\u7f16\u53f7\uff1a3b03f8270ec8)"}}`,
	} {
		if !overflowed(400, []byte(body)) {
			t.Errorf("%s isn't an overflow", body)
		}
		if got := failure(400, []byte(body)); got != failOther {
			t.Errorf("%s is a %s failure, want %q", body, got, failOther)
		}
		if retryable(400, []byte(body)) {
			t.Errorf("%s is asked of another account of the same model", body)
		}
	}
	// a limit on how fast, or on a day's allowance, isn't one on this
	// request's size: it may pass, and another member holds nothing better
	for _, msg := range []string{
		"context limit is 20 requests per minute",
		"context limit is 20 per minute",
		"invalid json in messages",
		"model not found",
	} {
		if overflowed(400, []byte(msg)) {
			t.Errorf("%q is taken for an overflow", msg)
		}
	}

	fresh(t)
	a := &scripted{replies: []reply{{400, "", `{"error":{"message":"` + tier + `","type":"invalid_request_error"}}`}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "Top", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/top","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || a.n != 1 || b.n != 1 {
		t.Fatalf("group: %d %s (a %d, b %d)", code, body, a.n, b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 || r.Tries[0].Status != 400 || r.Tries[0].Fail != failOverflow || r.Tries[0].Rest != nil || r.Tries[1].Rest != nil {
		t.Fatalf("tries %+v", r.Tries)
	}
}

// The same relay alone has no member to hand it to: the agent is told
// context_length_exceeded, the word its own API uses, so it compacts. The
// relay's "upgrade to Plus / Pro" is not the request's answer.
func TestTierContextCapAloneTellsTheAgentItOverflowed(t *testing.T) {
	fresh(t)
	const tier = "relaymoor: Free tier context limit is 272K. Shorten your prompt or upgrade to Plus / Pro.（请求编号：3b03f8270ec8）"
	a := &scripted{replies: []reply{{400, "", `{"error":{"message":"` + tier + `","type":"invalid_request_error"}}`}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	code, body := postAs(t, s, "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 400 || !strings.Contains(body, "context_length_exceeded") || a.n != 1 {
		t.Fatalf("alone: %d %s (asked %d)", code, body, a.n)
	}
}
