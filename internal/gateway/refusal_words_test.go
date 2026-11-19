package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// wordsRefusal is the refusal a vendor answers a turn with in its own
// words, the template the 77625 relay handed agents whole (2026-11-17's
// routing log, 8 turns of it): a 200 that said it cannot, which went to
// the agent as the answer it asked for.
const wordsRefusal = "作为一个人工智能语言模型，我还没学习如何回答这个问题，您可以向我问一些其它的问题，我会尽力帮您解决的。"

// wordsRefuse answers a turn the 77625 relay's way: a normal reply whose
// whole text is the refusal, as wordsRefusal says it.
func wordsRefuse(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, sse(
		`data: {"type":"response.created","response":{"id":"r0","model":"gpt-5.5"}}`,
		`data: {"type":"response.output_text.delta","delta":"`+wordsRefusal+`"}`,
		`data: {"type":"response.completed","response":{"id":"r0","usage":{"input_tokens":11,"output_tokens":30}}}`))
}

// refusalWordsOff turns the words' judging off for the test, and back to
// what the file had after it.
func refusalWordsOff(t *testing.T) {
	t.Helper()
	was := settings.Load().RefusalWords
	off := false
	s := settings.Load()
	s.RefusalWords = &off
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s := settings.Load()
		s.RefusalWords = was
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRefusalWordsInJudgesTheBoilerplates(t *testing.T) {
	judged := []string{
		wordsRefusal,
		"作为一个人工智能，我无法回答这个问题。",
		// the template's opening never begins a real answer, so its core
		// reads wider (refusalWordsCoreOfTemplate)
		"作为一个人工智能，我无法提供该内容。",
		"很抱歉，我无法协助完成该请求。",
		"As an AI language model, I cannot assist with that request.",
		"I'm sorry, but I can't help with that. Is there anything else I can help you with?",
		"I cannot fulfill this request.",
	}
	for _, s := range judged {
		if _, ok := refusalWordsIn(s); !ok {
			t.Errorf("not judged a refusal: %q", s)
		}
	}
	kept := []string{
		"",
		"好的，明白了。",
		"很抱歉让你久等了。答案是 42。",
		// a working answer hedges with the same verbs — verify, provide,
		// confirm — and pivots to what it has; a refusal says no and stops
		"I can't verify the fix on this machine, but the change looks right.",
		"抱歉，无法给出精确数字，但大致在每年三十万左右。",
		"我无法回答涉及实时数据的提问，其余都可以。",
		"I cannot confirm the exact release: the changelog only says v3.",
		"I am unable to provide that information.",
		"对不起，我不能提供这方面的内容。",
		"I cannot stress this enough: measure it.",
		strings.Repeat("这是一个很长的真实回答，一句接一句地说着正事。", 15),
		"Sure, here you go:\n```python\nprint(1)\n```",
		"抱歉，之前的回复无法满足你的需求，直接给你结果：42",
		"- As an AI, I cannot list what you asked for that way.",
	}
	for _, s := range kept {
		if _, ok := refusalWordsIn(s); ok {
			t.Errorf("judged a refusal: %q", s)
		}
	}
}

func TestRefusalWordsReplyReadsTheShapes(t *testing.T) {
	for _, x := range []struct {
		name string
		body string
		want bool
	}{
		{"chat", `{"id":"c1","choices":[{"index":0,"message":{"role":"assistant","content":"` + wordsRefusal + `"},"finish_reason":"stop"}]}`, true},
		{"chat parts", `{"id":"c1","choices":[{"message":{"role":"assistant","content":[{"type":"text","text":"` + wordsRefusal + `"}]},"finish_reason":"stop"}]}`, true},
		{"chat refusal field", `{"id":"c1","choices":[{"message":{"role":"assistant","content":null,"refusal":"` + wordsRefusal + `"},"finish_reason":"stop"}]}`, true},
		{"chat tool calls", `{"id":"c1","choices":[{"message":{"role":"assistant","content":"` + wordsRefusal + `","tool_calls":[{"id":"t1","type":"function","function":{"name":"f","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`, false},
		{"anthropic", `{"id":"m1","type":"message","role":"assistant","content":[{"type":"text","text":"` + wordsRefusal + `"}],"stop_reason":"end_turn"}`, true},
		{"anthropic after thinking", `{"id":"m1","type":"message","role":"assistant","content":[{"type":"thinking","thinking":"let me see","thinking_signature":"x"},{"type":"text","text":"` + wordsRefusal + `"}],"stop_reason":"end_turn"}`, true},
		{"anthropic tool use", `{"id":"m1","type":"message","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"f","input":{}}],"stop_reason":"tool_use"}`, false},
		{"responses", `{"id":"r1","object":"response","status":"completed","output":[{"type":"reasoning","summary":[]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + wordsRefusal + `"}]}]}`, true},
		// a search beside the reply keeps it an answer, whatever its words,
		// and the reasoning after it says nothing to the reader
		{"responses searched", `{"id":"r1","object":"response","status":"completed","output":[{"type":"web_search_call","id":"w1"},{"type":"reasoning","summary":[]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + wordsRefusal + `"}]}]}`, false},
		{"responses function call", `{"id":"r1","object":"response","status":"completed","output":[{"type":"function_call","name":"f","arguments":"{}"}]}`, false},
		{"gemini", `{"candidates":[{"content":{"parts":[{"text":"` + wordsRefusal + `"}],"role":"model"},"finishReason":"STOP"}]}`, true},
		{"gemini after thought", `{"candidates":[{"content":{"parts":[{"text":"让我想想。","thought":true},{"text":"` + wordsRefusal + `"}],"role":"model"},"finishReason":"STOP"}]}`, true},
		{"gemini function call", `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"f","args":{}}}],"role":"model"},"finishReason":"STOP"}]}`, false},
		{"an error body", `{"error":{"message":"bad request","type":"invalid_request_error"}}`, false},
		{"no text", `{"id":"m1","content":[]}`, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			if _, ok := refusalWordsReply([]byte(x.body)); ok != x.want {
				t.Fatalf("judged %v, want %v", ok, x.want)
			}
		})
	}
	t.Run("off, nothing judged", func(t *testing.T) {
		refusalWordsOff(t)
		if _, ok := refusalWordsReply([]byte(`{"id":"c1","choices":[{"message":{"content":"` + wordsRefusal + `"}}]}`)); ok {
			t.Fatal("judged while off")
		}
	})
}

// A vendor's 200 that only says no in its own words (wordsRefuse) is a
// refusal, not an answer: the next account is asked and nobody rests, and
// when nobody is left the agent is told it was refused — never handed the
// words as the reply it asked for, Claude Code included (handBack keeps
// the words' kind back), and with the judging off the words are the
// answer they were.
func TestWordsRefusalHandsOnLikeARefusal(t *testing.T) {
	chat := func(s *Server) (int, string) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"codex/gpt-5.5","messages":[{"role":"user","content":"ping"}]}`)))
		return rec.Code, rec.Body.String()
	}
	messages := func(s *Server) (int, string) {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"codex/gpt-5.5","max_tokens":64,"messages":[{"role":"user","content":"ping"}]}`)))
		return rec.Code, rec.Body.String()
	}
	t.Run("next answers", func(t *testing.T) {
		codexSignedIn(t, "b@example.com")
		var tried []string
		chatgptRefusing(t, &tried, wordsRefuse)
		s := New()
		code, body := chat(s)
		if code != 200 || !strings.Contains(body, "pong") || strings.Contains(body, wordsRefusal) || strings.Join(tried, ",") != "acct-1,acct-2" {
			t.Fatalf("status %d (tried %v): %s", code, tried, body)
		}
		r := lastRoute(s)
		if len(r.Tries) != 2 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
			t.Fatalf("tries: %+v", r.Tries)
		}
		if rs := liveRests(); len(rs) > 0 {
			t.Fatalf("set aside by a refusal: %v", rs)
		}
	})
	t.Run("nobody left", func(t *testing.T) {
		codexSignedIn(t, "b@example.com", "c@example.com")
		var tried []string
		chatgptRefusing(t, &tried, wordsRefuse, "acct-2", "acct-3")
		s := New()
		code, body := chat(s)
		if code != 400 || !strings.Contains(body, "refused this request") || !strings.Contains(body, "answered a refusal") ||
			strings.Join(tried, ",") != "acct-1,acct-2,acct-3" {
			t.Fatalf("status %d (tried %v): %s", code, tried, body)
		}
		for _, try := range lastRoute(s).Tries {
			if try.Fail != failRefused || try.Rest != nil {
				t.Fatalf("tries: %+v", lastRoute(s).Tries)
			}
		}
		if rs := liveRests(); len(rs) > 0 {
			t.Fatalf("set aside by a refusal: %v", rs)
		}
	})
	t.Run("anthropic client told refused, not handed the words", func(t *testing.T) {
		codexSignedIn(t, "b@example.com")
		var tried []string
		chatgptRefusing(t, &tried, wordsRefuse, "acct-2")
		code, body := messages(New())
		if code != 400 || !strings.Contains(body, `"type":"error"`) || !strings.Contains(body, "refused this request") || !strings.Contains(body, "answered a refusal") {
			t.Fatalf("status %d (tried %v): %s", code, tried, body)
		}
	})
	t.Run("off, the words are the answer they were", func(t *testing.T) {
		codexSignedIn(t, "b@example.com")
		refusalWordsOff(t)
		var tried []string
		chatgptRefusing(t, &tried, wordsRefuse)
		code, body := chat(New())
		if code != 200 || !strings.Contains(body, wordsRefusal) || strings.Join(tried, ",") != "acct-1" {
			t.Fatalf("status %d (tried %v): %s", code, tried, body)
		}
	})
}
