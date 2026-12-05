package failwords

import "testing"

// vendorNotice is 77625's maintenance announcement, as it served it under a
// 200 answer.
const vendorNotice = "77625开始更新版本啦，所以稍候再来吧！"

// The cut words are the plugin errors the gateway asks again for, and not an
// unreadable call or an ordinary answer that mentions a tool call.
func TestCutWords(t *testing.T) {
	for _, c := range []struct {
		name string
		msg  string
		cut  bool
	}{
		{"trae cut short", "Trae CN: the model's tool call, written as text, was cut short; it is not sent on as the answer", true},
		{"qoder nameless", "the model's native tool call has no name; it is not sent on as a tool", true},
		{"orcaterm text call", "OrcaTerm: the model wrote a tool call as text; OrcaTerm was sent no tools, so it can't be run, and it is not sent on as the answer", true},
		{"stable code", `{"error":{"message":"something","code":"text_tool_call"}}`, true},
		{"bare stable code", "text_tool_call", true},
		{"unreadable call is whole", "Trae CN: the model's tool call, written as text, can't be read; it is not sent on as the answer", false},
		{"ordinary answer", "OK", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Cut(c.msg); got != c.cut {
				t.Fatalf("Cut(%q) = %v, want %v", c.msg, got, c.cut)
			}
			if got := CutBytes([]byte(c.msg)); got != c.cut {
				t.Fatalf("CutBytes(%q) = %v, want %v", c.msg, got, c.cut)
			}
		})
	}
}

// The notice words read an error body: the generic maintenance wording the
// gateway knows, and the sentence 77625 served. NoticeSaid is the stricter
// 2xx test: only the whole reply as one announcement.
func TestNoticeWords(t *testing.T) {
	for _, c := range []struct {
		name   string
		said   string
		notice bool
		whole  bool
	}{
		{"the vendor's sentence", vendorNotice, true, true},
		{"the bare sentence", "开始更新版本啦，所以稍候再来吧！", true, true},
		{"temporarily unavailable", "temporarily unavailable", true, false},
		{"under maintenance", "The service is under maintenance", true, false},
		{"a service upgrading", "The service is upgrading, please try again soon", true, true},
		{"a short answer using the words", "正在升级依赖，请稍候", true, false},
		{"an answer mentioning maintenance", "The site will be under maintenance tonight.", true, false},
		{"a notice with a second sentence", vendorNotice + "请稍后。", true, false},
		{"a code block", "```\n" + vendorNotice + "\n```", true, false},
		{"an ordinary answer", "OK", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Notice(c.said); got != c.notice {
				t.Fatalf("Notice(%q) = %v, want %v", c.said, got, c.notice)
			}
			if got := NoticeSaid(c.said); got != c.whole {
				t.Fatalf("NoticeSaid(%q) = %v, want %v", c.said, got, c.whole)
			}
		})
	}
}

// A request too long for the model is a request error (400, 413, 422) whose
// words say so; a max_tokens cap, a rate limit and a server error are not.
func TestOverflowWords(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		msg    string
		want   bool
	}{
		{"context_length_exceeded", 400, "context_length_exceeded", true},
		{"prompt too long", 400, "prompt is too long: 200000 tokens > 100000 maximum", true},
		{"model token limit", 400, "exceeded model token limit", true},
		{"Chinese content too long", 400, "内容太长了，请精简输入或开启新对话", true},
		{"input token exceed the limit", 400, "Input token exceed the limit", true},
		{"a 413 byte cap", 413, "request body too large", false},
		{"a 422", 422, "maximum context length is 128000 tokens", true},
		{"the reply's max_tokens", 400, "max_tokens exceeds the maximum", false},
		{"a rate limit", 429, "too many tokens, please wait", false},
		{"a rate limit under 400", 400, "rate limit reached", false},
		{"a server error", 500, "context length exceeded", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Overflow(c.status, c.msg); got != c.want {
				t.Fatalf("Overflow(%d, %q) = %v, want %v", c.status, c.msg, got, c.want)
			}
		})
	}
}

// RetryableCut is both word lists: what failure() asks again for.
func TestRetryableCut(t *testing.T) {
	if !RetryableCut("temporarily unavailable") {
		t.Error("a maintenance notice is not retryable")
	}
	if !RetryableCut("the model's tool call, written as text, was cut short") {
		t.Error("a cut is not retryable")
	}
	if RetryableCut("insufficient quota") {
		t.Error("a spent quota was taken for a retryable cut")
	}
}

// The stream hint's pre-filter may be cheaper than the words, but it must
// miss none of them: a family with no seed (Qoder's "no name") still gets
// its hint.
func TestHasCutHint(t *testing.T) {
	for _, c := range []struct {
		name string
		body string
		hint bool
	}{
		{"cut short", "the model's tool call, written as text, was cut short", true},
		{"no name, no seed", "the model's native tool call has no name; it is not sent on as a tool", true},
		{"the stable code", `data: {"error":{"message":"hi","code":"text_tool_call"}}`, true},
		{"a notice", "系统维护", true},
		{"an ordinary reply", `data: {"choices":[{"delta":{"content":"hello"}}]}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := HasCutHint([]byte(c.body)); got != c.hint {
				t.Fatalf("HasCutHint(%q) = %v, want %v", c.body, got, c.hint)
			}
		})
	}
}

// MayNotice is the stream's cheap pre-filter for a maintenance notice: every
// shape NoticeSentence knows has one of its seeds.
func TestMayNotice(t *testing.T) {
	for _, c := range []struct {
		name string
		ev   string
		want bool
	}{
		{"Chinese upgrade", `data: {"delta":{"content":"服务正在升级，请稍候"}}`, true},
		{"English maintenance", `data: {"delta":{"content":"down for maintenance"}}`, true},
		{"a normal answer", `data: {"delta":{"content":"hello"}}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MayNotice([]byte(c.ev)); got != c.want {
				t.Fatalf("MayNotice(%q) = %v, want %v", c.ev, got, c.want)
			}
		})
	}
}
