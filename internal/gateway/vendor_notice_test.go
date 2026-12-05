package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A vendor's maintenance/upgrade notice served as a normal 200 completion is
// not an answer: 77625 answered every subagent with this during its update,
// and the gateway handed it on as the turn's reply. It fails as a notice,
// asked again, then of the next member, nobody resting.
const vendorNotice = "77625开始更新版本啦，所以稍候再来吧！"

func noticeChat(content string) string {
	return `{"id":"n","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"` + content + `"},"finish_reason":"stop"}]}`
}

func TestVendorNoticeIsNotAnAnswer(t *testing.T) {
	msg, ok := noticeReply([]byte(noticeChat(vendorNotice)))
	if !ok || !strings.Contains(msg, "updating") || !strings.Contains(msg, vendorNotice) {
		t.Fatalf("noticeReply = %q, %v; want the vendor's notice", msg, ok)
	}
	if got := failure(502, []byte(msg)); got != failNotice {
		t.Errorf("failure(502, notice) = %s, want %s", got, failNotice)
	}
	// the sentence without the vendor's tag is the same notice
	if _, ok := noticeReply([]byte(noticeChat("开始更新版本啦，所以稍候再来吧！"))); !ok {
		t.Errorf("the bare notice sentence was not taken for a notice")
	}

	// an ordinary short answer is a reply
	if _, ok := noticeReply([]byte(chatOK)); ok {
		t.Errorf("an ordinary answer was taken for a notice")
	}
	// a long answer that mentions maintenance is a reply
	long := noticeChat(strings.Repeat("maintenance is part of the answer, ", 12))
	if _, ok := noticeReply([]byte(long)); ok {
		t.Errorf("a long answer mentioning maintenance was taken for a notice")
	}
	// a reply with a tool call is a reply
	tool := `{"choices":[{"message":{"content":"","tool_calls":[{"id":"1","type":"function","function":{"name":"x","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`
	if _, ok := noticeReply([]byte(tool)); ok {
		t.Errorf("a tool call was taken for a notice")
	}
}

// A short answer that mentions a word a maintenance notice may use is an
// answer, not a notice: the words alone don't make one. The whole reply must
// be one announcement sentence (noticeSentence).
func TestShortAnswerWithNoticeWordsIsAnAnswer(t *testing.T) {
	for _, answer := range []string{
		"正在升级依赖，请稍候",
		"The site will be under maintenance tonight.",
	} {
		if msg, ok := noticeReply([]byte(noticeChat(answer))); ok {
			t.Errorf("noticeReply(%q) = %q; a short answer is not a notice", answer, msg)
		}
	}
}

// A notice is the whole reply: a second sentence or a code block beside the
// announcement makes it an answer.
func TestNoticeIsOneWholeSentence(t *testing.T) {
	for _, body := range []string{
		vendorNotice + "请稍后。",
		"```\\n" + vendorNotice + "\\n```",
	} {
		if msg, ok := noticeReply([]byte(noticeChat(body))); ok {
			t.Errorf("noticeReply(%q) = %q; want an answer", body, msg)
		}
	}
}

// The generic words still classify an error body as a notice failure: they
// moved out of the 2xx test, not out of failure(). The account did nothing
// wrong, and the request is asked again.
func TestNoticeWordsStayInFailure(t *testing.T) {
	for _, body := range []string{"temporarily unavailable", "under maintenance", "系统维护"} {
		if got := failure(502, []byte(body)); got != failNotice {
			t.Errorf("failure(502, %q) = %s; want %s", body, got, failNotice)
		}
	}
}

// Those same short answers go to the agent as they came, with no re-ask and
// no failNotice.
func TestShortAnswerWithNoticeWordsGoesThrough(t *testing.T) {
	for _, answer := range []string{
		"正在升级依赖，请稍候",
		"The site will be under maintenance tonight.",
	} {
		t.Run(answer, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "application/json", noticeChat(answer)}}}
			scriptedOn(t, "a", provider.Chat, a)
			s := New()
			code, body := postAs(t, s, "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || !strings.Contains(body, answer) {
				t.Fatalf("%d %s; want the answer as it came", code, body)
			}
			if a.n != 1 {
				t.Fatalf("the answer was asked %d times; want it handed on as it came", a.n)
			}
		})
	}
}

// The notice is asked again once on the same member (the vendor may be back),
// then the next member answers; nobody rests for it.
func TestVendorNoticeFailsOver(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "application/json", noticeChat(vendorNotice)}}}
	b := &scripted{replies: []reply{{200, "application/json", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") {
		t.Fatalf("%d %s", code, body)
	}
	if a.n != 2 || b.n != 1 {
		t.Fatalf("a asked %d, b %d; want the notice re-asked once, then b", a.n, b.n)
	}
	if s.resting("a") || s.resting("b") {
		t.Fatalf("nobody rests for a notice: a %v, b %v", s.resting("a"), s.resting("b"))
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) < 2 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v", r.Tries)
	}
}
