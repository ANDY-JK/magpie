package gateway

import (
	"strings"
	"testing"
)

// The failure words are kept in one place. Every consumer reads the same
// predicate, so a new plugin's cut or a vendor's maintenance wording is
// added once; these tests pin that the one place still says what the
// gateway's decisions have always said.
func TestFailureSignatureRegistry(t *testing.T) {
	for _, c := range []struct {
		name string
		msg  string
		cut  bool
		kind string
	}{
		{"trae cut short", "Trae CN: the model's tool call, written as text, was cut short; it is not sent on as the answer", true, failCut},
		{"qoder nameless", "the model's native tool call has no name; it is not sent on as a tool", true, failCut},
		{"orcaterm text call", "OrcaTerm: the model wrote a tool call as text; OrcaTerm was sent no tools, so it can't be run, and it is not sent on as the answer", true, failCut},
		{"orcaterm code", `{"error":{"message":"something","code":"text_tool_call"}}`, true, failCut},
		{"vendor notice", "77625开始更新版本啦，所以稍候再来吧！", true, failNotice},
		{"unreadable call stays a failure of its own", "Trae CN: the model's tool call, written as text, can't be read; it is not sent on as the answer", false, failOther},
		{"an ordinary answer", "OK", false, ""},
		{"a long answer mentioning maintenance", "Our maintenance window is on Tuesday. " + "Here is the full answer to your question about deployment scheduling and rollback. ", false, ""},
	} {
		if got := retryableCut(c.msg); got != c.cut {
			t.Errorf("%s: retryableCut = %v, want %v", c.name, got, c.cut)
		}
		if c.kind != "" {
			if got := failure(502, []byte(c.msg)); got != c.kind {
				t.Errorf("%s: failure = %s, want %s", c.name, got, c.kind)
			}
		}
		if c.cut && !rawHasCutHint([]byte(c.msg)) {
			t.Errorf("%s: rawHasCutHint missed a cut", c.name)
		}
	}
	if !rawHasCutHint([]byte(`data: {"error":{"message":"hi","code":"` + textCallCode + `"}}`)) {
		t.Error("rawHasCutHint missed the stable code")
	}
	if rawHasCutHint([]byte(`data: {"choices":[{"delta":{"content":"hello"}}]}`)) {
		t.Error("rawHasCutHint took an ordinary reply for a cut")
	}
}

// A first delta may be only part of a vendor's maintenance announcement: the
// hold asks whether the text so far could still become one, so the next
// delta completes it. The check must not hold an ordinary answer that merely
// begins like one, nor one that is already a second sentence.
func TestNoticeCouldBe(t *testing.T) {
	for _, c := range []struct {
		name  string
		said  string
		could bool
	}{
		{"the vendor's tag alone", "77625", true},
		{"the sentence's start", "开始更", true},
		{"a verb with another noun", "正在升级依赖", false},
		{"the whole sentence", vendorNotice, true},
		{"an English start", "The serv", true},
		{"an English sentence", "the service is updating, please try again later", true},
		{"an English answer with the same opening", "the service is great", false},
		{"an unrelated answer", "Here is the code you asked for", false},
		{"a second sentence", "开始更新版本啦。稍候再来吧！", false},
		{"too long", "开始更新版本" + strings.Repeat("啊", noticeMost), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := noticeCouldBe(c.said); got != c.could {
				t.Fatalf("noticeCouldBe(%q) = %v, want %v", c.said, got, c.could)
			}
		})
	}
}
