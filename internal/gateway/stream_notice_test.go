package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A vendor can put its maintenance notice into the first chunk of a stream
// instead of an error event. It must not go to the agent as the answer: the
// hold keeps it, and when the stream ends still saying nothing else the try
// fails as a notice — asked again, then the next member, nobody resting.
var streamNotice = sse(
	`data: `+chatText("m", vendorNotice),
	`data: `+chatStop("m"),
	`data: [DONE]`)

// anthropicSaidStream is a Messages stream saying one text.
func anthropicSaidStream(said string) string {
	return sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m1","role":"assistant","model":"m","content":[],"usage":{"input_tokens":3}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"`+said+`"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
}

// responsesSaidStream is a Responses stream saying one text: its delta, then
// the done event that says the same text again, as OpenAI sends them.
func responsesSaidStream(said string) string {
	return sse(
		`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}`,
		`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"`+said+`"}`,
		`event: response.output_text.done`+"\n"+`data: {"type":"response.output_text.done","text":"`+said+`"}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r1","status":"completed","usage":{"input_tokens":3,"output_tokens":4}}}`)
}

// geminiSaidStream is a Gemini stream saying one text, its finish in the
// same chunk.
func geminiSaidStream(said string) string {
	return sse(`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"` + said + `"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":4}}`)
}

// geminiNoticeStream is the notice alone, then the finish chunk: the hold
// must not take the finish for the answer.
var geminiNoticeStream = sse(
	`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"`+vendorNotice+`"}]}}]}`,
	`data: {"candidates":[{"content":{"role":"model","parts":[]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":4}}`)

// streamNoticeText reads the text out of every protocol's content event.
func TestStreamNoticeTextReadsEveryProtocol(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   string
	}{
		{"chat", `data: ` + chatText("m", vendorNotice)},
		{"chat delta", `data: {"delta":{"content":"` + vendorNotice + `"}}`},
		{"chat message", `data: {"message":{"content":"` + vendorNotice + `"}}`},
		{"anthropic delta", `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + vendorNotice + `"}}`},
		{"anthropic block", `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"` + vendorNotice + `"}}`},
		{"responses delta", `data: {"type":"response.output_text.delta","delta":"` + vendorNotice + `"}`},
		{"responses done", `data: {"type":"response.output_text.done","text":"` + vendorNotice + `"}`},
		{"gemini", `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"` + vendorNotice + `"}]}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			said, ok := streamNoticeText([]byte(tc.ev))
			if !ok || said != vendorNotice {
				t.Fatalf("streamNoticeText = %q, %v; want the notice", said, ok)
			}
		})
	}
}

// The notice is held in every protocol's stream shape, not only Chat's:
// Anthropic's delta.text, Responses' string delta and its done event, and
// Gemini's parts. Asked again once, then the next member answers.
func TestVendorNoticeInStreamFailsOver(t *testing.T) {
	for _, tc := range []struct {
		name   string
		proto  provider.Protocol
		path   string
		ask    string
		notice string
		answer string
	}{
		{"chat", provider.Chat, "/v1/chat/completions",
			`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
			streamNotice, chatStreamSaid("from b")},
		{"anthropic", provider.Anthropic, "/v1/messages",
			`{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`,
			anthropicSaidStream(vendorNotice), anthropicSaidStream("from b")},
		{"responses", provider.Responses, "/v1/responses",
			codexAsk, responsesSaidStream(vendorNotice), responsesSaidStream("from b")},
		{"gemini", provider.Gemini, "/v1beta/models/group/g:streamGenerateContent?alt=sse",
			`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
			geminiNoticeStream, geminiSaidStream("from b")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", tc.notice}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", tc.answer}}}
			scriptedOn(t, "a", tc.proto, a)
			scriptedOn(t, "b", tc.proto, b)
			refusalGroup(t, "a/m", "b/m")
			s := New()
			code, body := sendTo(s, tc.path, tc.ask)
			if code != 200 || !strings.Contains(body, "from b") || strings.Contains(body, vendorNotice) {
				t.Fatalf("%d %s (a %d, b %d)", code, body, a.n, b.n)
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
		})
	}
}

// More content after the held notice is a reply after all: the whole held
// stream goes through, in every protocol.
func TestStreamNoticeLetsALaterAnswerThrough(t *testing.T) {
	for _, tc := range []struct {
		name   string
		proto  provider.Protocol
		path   string
		ask    string
		stream string
	}{
		{"chat", provider.Chat, "/v1/chat/completions",
			`{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
			sse(`data: `+chatText("m", vendorNotice), `data: `+chatText("m", "from b"), `data: `+chatStop("m"), `data: [DONE]`)},
		{"anthropic", provider.Anthropic, "/v1/messages",
			`{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`,
			sse(
				`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m1","role":"assistant","model":"m","content":[],"usage":{"input_tokens":3}}}`,
				`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"`+vendorNotice+`"}}`,
				`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"from b"}}`,
				`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
				`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
				`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)},
		{"responses", provider.Responses, "/v1/responses",
			`{"model":"a/m","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`,
			sse(
				`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}`,
				`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"`+vendorNotice+`"}`,
				`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"from b"}`,
				`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r1","status":"completed","usage":{"input_tokens":3,"output_tokens":4}}}`)},
		{"gemini", provider.Gemini, "/v1beta/models/a/m:streamGenerateContent?alt=sse",
			`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
			sse(
				`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"`+vendorNotice+`"}]}}]}`,
				`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"from b"}]}}]}`,
				`data: {"candidates":[{"content":{"role":"model","parts":[]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":4}}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", tc.stream}}}
			scriptedOn(t, "a", tc.proto, a)
			s := New()
			code, body := sendTo(s, tc.path, tc.ask)
			if code != 200 || !strings.Contains(body, "from b") {
				t.Fatalf("%d %s", code, body)
			}
			if a.n != 1 {
				t.Fatalf("the answer after the notice was asked %d times", a.n)
			}
		})
	}
}

// A short answer whose first chunk mentions maintenance is an answer, not a
// notice, and goes through as it came.
func TestStreamShortAnswerWithNoticeWordsGoesThrough(t *testing.T) {
	fresh(t)
	answer := "正在升级依赖，请稍候"
	stream := sse(
		`data: `+chatText("m", answer),
		`data: `+chatStop("m"),
		`data: [DONE]`)
	a := &scripted{replies: []reply{{200, "text/event-stream", stream}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	code, body := postAs(t, s, "", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, answer) {
		t.Fatalf("%d %s; want the answer as it came", code, body)
	}
	if a.n != 1 {
		t.Fatalf("the answer was asked %d times; want it handed on as it came", a.n)
	}
}

// A normal answer whose first chunk mentions maintenance in a longer reply
// is not a notice: it goes through whole, and nothing is re-asked.
func TestStreamNoticeDoesNotSwallowAnAnswer(t *testing.T) {
	fresh(t)
	answer := "Our maintenance window moved; here is the answer you asked for."
	stream := sse(
		`data: `+chatText("m", answer),
		`data: `+chatStop("m"),
		`data: [DONE]`)
	a := &scripted{replies: []reply{{200, "text/event-stream", stream}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	code, body := postAs(t, s, "", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, answer) {
		t.Fatalf("%d %s", code, body)
	}
	if a.n != 1 {
		t.Fatalf("the answer was re-asked %d times", a.n)
	}
}

// splitDelta is one text event of proto, as a vendor that writes its notice
// in several deltas sends it: a delta of the protocol's own shape.
func splitDelta(proto provider.Protocol, said string) string {
	switch proto {
	case provider.Anthropic:
		return `event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + said + `"}}`
	case provider.Responses:
		return `event: response.output_text.delta` + "\n" + `data: {"type":"response.output_text.delta","delta":"` + said + `"}`
	case provider.Gemini:
		return `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"` + said + `"}]}}]}`
	default:
		return `data: ` + chatText("m", said)
	}
}

// splitNoticeStream is one protocol's stream saying first and second as two
// different text deltas, then, when then is not "", one more answer event,
// and the protocol's end. Responses' done event repeats both deltas, as the
// API sends it.
func splitNoticeStream(proto provider.Protocol, first, second, then string) string {
	switch proto {
	case provider.Anthropic:
		events := []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"m1","role":"assistant","model":"m","content":[],"usage":{"input_tokens":3}}}`,
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			splitDelta(proto, first),
			splitDelta(proto, second),
		}
		if then != "" {
			events = append(events, splitDelta(proto, then))
		}
		events = append(events,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
		return sse(events...)
	case provider.Responses:
		events := []string{
			`event: response.created` + "\n" + `data: {"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}`,
			splitDelta(proto, first),
			splitDelta(proto, second),
			`event: response.output_text.done` + "\n" + `data: {"type":"response.output_text.done","text":"` + first + second + `"}`,
		}
		if then != "" {
			events = append(events, splitDelta(proto, then))
		}
		events = append(events,
			`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r1","status":"completed","usage":{"input_tokens":3,"output_tokens":4}}}`)
		return sse(events...)
	case provider.Gemini:
		events := []string{splitDelta(proto, first), splitDelta(proto, second)}
		if then != "" {
			events = append(events, splitDelta(proto, then))
		}
		events = append(events,
			`data: {"candidates":[{"content":{"role":"model","parts":[]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":4}}`)
		return sse(events...)
	default:
		events := []string{`data: ` + chatText("m", first), `data: ` + chatText("m", second)}
		if then != "" {
			events = append(events, `data: `+chatText("m", then))
		}
		events = append(events, `data: `+chatStop("m"), `data: [DONE]`)
		return sse(events...)
	}
}

// noticeAnswerStream is one protocol's whole answer saying said.
func noticeAnswerStream(proto provider.Protocol, said string) string {
	switch proto {
	case provider.Anthropic:
		return anthropicSaidStream(said)
	case provider.Responses:
		return responsesSaidStream(said)
	case provider.Gemini:
		return geminiSaidStream(said)
	default:
		return chatStreamSaid(said)
	}
}

// splitNoticeCases split the vendor's sentence at a different point for
// each protocol: after the comma, after the vendor's tag alone, inside the
// version words, and before the invitation.
var splitNoticeCases = []struct {
	name  string
	proto provider.Protocol
	path  string
	ask   string
	parts [2]string
}{
	{"chat", provider.Chat, "/v1/chat/completions",
		`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
		[2]string{"77625开始更新版本啦，", "所以稍候再来吧！"}},
	{"anthropic", provider.Anthropic, "/v1/messages",
		`{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`,
		[2]string{"77625", "开始更新版本啦，所以稍候再来吧！"}},
	{"responses", provider.Responses, "/v1/responses", codexAsk,
		[2]string{"77625开始更新", "版本啦，所以稍候再来吧！"}},
	{"gemini", provider.Gemini, "/v1beta/models/group/g:streamGenerateContent?alt=sse",
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
		[2]string{"77625开始更新版本啦，所以", "稍候再来吧！"}},
}

// A notice a vendor split across different text deltas is one notice, not
// two answers: the sum of the deltas is read, and the try fails as a notice
// — asked again, then the next member, nobody resting.
func TestVendorNoticeSplitAcrossDeltas(t *testing.T) {
	for _, c := range splitNoticeCases {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			stream := splitNoticeStream(c.proto, c.parts[0], c.parts[1], "")
			a := &scripted{replies: []reply{{200, "text/event-stream", stream}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", noticeAnswerStream(c.proto, "from b")}}}
			scriptedOn(t, "a", c.proto, a)
			scriptedOn(t, "b", c.proto, b)
			refusalGroup(t, "a/m", "b/m")
			s := New()
			code, body := sendTo(s, c.path, c.ask)
			if code != 200 || !strings.Contains(body, "from b") {
				t.Fatalf("%d %s (a %d, b %d)", code, body, a.n, b.n)
			}
			if strings.Contains(body, c.parts[0]) || strings.Contains(body, c.parts[1]) {
				t.Fatalf("the notice went to the agent as the answer: %s", body)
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
		})
	}
}

// An answer after a split notice lets the whole held reply through: the
// notice was part of what the vendor said, and no event of it is lost.
func TestSplitNoticeThenAnswerGoesThrough(t *testing.T) {
	for _, c := range splitNoticeCases {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			const answer = "from the same member"
			stream := splitNoticeStream(c.proto, c.parts[0], c.parts[1], answer)
			a := &scripted{replies: []reply{{200, "text/event-stream", stream}}}
			scriptedOn(t, "a", c.proto, a)
			refusalGroup(t, "a/m")
			s := New()
			code, body := sendTo(s, c.path, c.ask)
			if code != 200 || !strings.Contains(body, answer) {
				t.Fatalf("%d %s", code, body)
			}
			if !strings.Contains(body, c.parts[0]) || !strings.Contains(body, c.parts[1]) {
				t.Fatalf("the held notice was not let through with the answer: %s", body)
			}
			if a.n != 1 {
				t.Fatalf("the answer after the notice was asked %d times", a.n)
			}
		})
	}
}
