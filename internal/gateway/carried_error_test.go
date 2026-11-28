package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// What monater's OpenAI-format provider answered for gpt-6.1-sol, with
// HTTP 200 (Discord, #general): word for word.
const carriedTPM = "Rate limit reached for gpt-6.1-sol in organization org-xxx on tokens per min (TPM): Limit 500000000, Used 499954050, Requested 101782. Please try again in 6ms. Visit https://platform.openai.com/account/rate-limits to learn more."

var carriedTPMBody = `{"error":{"message":"` + carriedTPM + `","type":"tokens","param":null,"code":"rate_limit_exceeded"}}`

const carriedQuotaBody = `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","param":null,"code":"insufficient_quota"}}`

// An error a reply carried under a 200 fails as the same error with its
// real status does: the minute limit is a rate limit, not a plan used up,
// and insufficient_quota stays out of credit.
func TestCarriedErrorFailsAsItsStatus(t *testing.T) {
	c := candidate{p: provider.Provider{ID: "custom", Chat: "https://relay.example/v1", Key: "k"}, model: "gpt-6.1-sol"}
	for _, body := range []string{carriedTPM, carriedTPMBody, carriedQuotaBody} {
		want := failure(429, []byte(body))
		if got := failure(200, []byte(body)); got != want {
			t.Errorf("failure(200, %s) = %s, want %s as at 429", body, got, want)
		}
		if got := failureOf(c, 200, []byte(body)); got != want {
			t.Errorf("failureOf(200, %s) = %s, want %s as at 429", body, got, want)
		}
	}
	if got := failure(200, []byte(carriedTPM)); got != failRate {
		t.Errorf("the TPM limit at 200 is %s, want %s", got, failRate)
	}
	if got := failure(200, []byte(carriedQuotaBody)); got != failCredit {
		t.Errorf("insufficient_quota at 200 is %s, want %s", got, failCredit)
	}
	// minute limits that name themselves a rate limit fail the same at 200
	for body, want := range minuteLimitBodies {
		if streamStatus(string(wordsOf([]byte(body)))) != 429 {
			continue
		}
		if got := failure(200, []byte(body)); got != want {
			t.Errorf("failure(200, %s) = %s, want %s", body, got, want)
		}
	}
}

// The rest a 200-carried minute limit leaves is a rate limit's, shown
// with the 429 it stands for, not "200 quota used up".
func TestCarriedMinuteLimitRestsAMinute(t *testing.T) {
	old := allowances
	defer func() { allowances = old }()
	allowances = func(string) map[string]provider.Allowance { return nil }
	clineRestsCleared(t)
	s := &Server{}
	p := provider.Provider{ID: "custom", Chat: "https://relay.example/v1", Key: "k"}
	c := candidate{p: p, model: "gpt-6.1-sol", rest: p.ID}
	r := s.restAfter(c, 200, nil, []byte(carriedTPM))
	if left := time.Until(r.Until); r.Why != failRate || r.Status != 429 || left > 2*time.Minute || left <= 0 {
		t.Errorf("rests %v as %s (%d, by %s), want a rate limit's minute at 429", left, r.Why, r.Status, r.By)
	}
}

// errorReply knows a whole 200 that is only an error from a reply.
func TestErrorReply(t *testing.T) {
	for body, want := range map[string]int{
		carriedTPMBody:   429,
		carriedQuotaBody: 402,
		`{"type":"error","error":{"type":"rate_limit_error","message":"Number of request tokens has exceeded your per-minute rate limit"}}`:   429,
		`{"error":"Rate limit reached, please try again later"}`:                                                                              429,
		`{"id":"r1","object":"response","status":"failed","output":[],"error":{"code":"rate_limit_exceeded","message":"` + carriedTPM + `"}}`: 429,
	} {
		status, msg, ok := errorReply([]byte(body))
		if !ok || status != want || msg == "" {
			t.Errorf("errorReply(%s) = %d %q %v, want %d", body, status, msg, ok, want)
		}
	}
	for _, body := range []string{
		chatOK,
		`{"id":"r1","object":"response","status":"completed","output":[{"type":"message"}],"error":null}`,
		`{"error":null,"choices":[{"message":{"content":"hi"}}]}`,
		`{"error":""}`,
		`{"error":{}}`,
		`not json`,
	} {
		if _, _, ok := errorReply([]byte(body)); ok {
			t.Errorf("errorReply(%s) took a reply for an error", body)
		}
	}
}

// A whole 200 that is only an error is booked failed, with its words.
func TestSnifferBooksA200Error(t *testing.T) {
	sn := newSniffer(provider.Chat, "application/json")
	sn.write([]byte(carriedTPMBody))
	sn.settleWhole()
	if !strings.Contains(sn.failed, "Rate limit reached for gpt-6.1-sol") {
		t.Errorf("failed = %q", sn.failed)
	}
	ok := newSniffer(provider.Chat, "application/json")
	ok.write([]byte(chatOK))
	ok.settleWhole()
	if ok.failed != "" {
		t.Errorf("an answer booked failed: %q", ok.failed)
	}
}

func firstTry(t *testing.T, s *Server) Try {
	t.Helper()
	if len(s.trace.routes) == 0 || len(s.trace.routes[len(s.trace.routes)-1].Tries) == 0 {
		t.Fatal("no try traced")
	}
	return s.trace.routes[len(s.trace.routes)-1].Tries[0]
}

// A non-streamed 200 whose body is only monater's TPM error is retried as
// a rate limit, and the agent gets the answer, not the error as one.
func TestCarriedErrorBodyRetriedAsRate(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	a := &scripted{replies: []reply{{200, "", carriedTPMBody}, {200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	code, body := postAs(t, s, "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || a.n != 2 {
		t.Fatalf("%d %s (asked %d times)", code, body, a.n)
	}
	if try := firstTry(t, s); try.Fail != failRate {
		t.Errorf("first try failed as %q, want %q", try.Fail, failRate)
	}
}

// The same on the Responses route.
func TestCarriedErrorBodyRetriedAsRateOnResponses(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	failed := `{"id":"r0","object":"response","status":"failed","output":[],"error":{"code":"rate_limit_exceeded","message":"` + carriedTPM + `"}}`
	done := `{"id":"r1","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]}]}`
	a := &scripted{replies: []reply{{200, "", failed}, {200, "", done}}}
	responsesOn(t, "a", a)
	s := New()
	code, body := sendTo(s, "/v1/responses", `{"model":"a/m","input":"hi"}`)
	if code != 200 || !strings.Contains(body, "hello") || a.n != 2 {
		t.Fatalf("%d %s (asked %d times)", code, body, a.n)
	}
	if try := firstTry(t, s); try.Fail != failRate {
		t.Errorf("first try failed as %q, want %q", try.Fail, failRate)
	}
}

// Nobody is left after a non-streamed 200 whose body is only monater's TPM
// error: the agent is told that error at the status it stands for, not
// handed the member's 200 and the error as if it were the answer.
func TestCarriedErrorBodyWithNoMemberLeftIsAnError(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	a := &scripted{replies: []reply{{200, "", carriedTPMBody}}}
	scriptedOn(t, "a", provider.Chat, a)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusTooManyRequests || !strings.Contains(body, "rate_limit_error") ||
		!strings.Contains(body, "tokens per min") {
		t.Fatalf("%d %s (asked %d times): want the 429 it stands for as the client's error", code, body, a.n)
	}
	if strings.TrimSpace(body) == carriedTPMBody || strings.Contains(body, `"type":"tokens"`) {
		t.Errorf("the member's 200 error body went back as the answer: %s", body)
	}
}

// The same for an agent that asked for a stream but whose member answered
// in JSON: the agent gets the error status before any stream begins.
func TestCarriedErrorBodyToAStreamingAgentIsAnError(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	a := &scripted{replies: []reply{{200, "", carriedTPMBody}}}
	scriptedOn(t, "a", provider.Chat, a)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusTooManyRequests || !strings.Contains(body, "rate_limit_error") {
		t.Fatalf("%d %s (asked %d times): want the 429, not a stream of the error", code, body, a.n)
	}
	if strings.Contains(body, "data:") {
		t.Errorf("the error body went as events of a reply: %s", body)
	}
}

// Both members answered a 200 with only the error body (the ZCode turn):
// the agent has an error status and the client's error shape at the end,
// never a 200 with a member's carried error passed off as the answer.
func TestBothMembersCarriedErrorBodiesWithNoOneLeftIsAnError(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	a := &scripted{replies: []reply{{200, "", carriedTPMBody}}}
	b := &scripted{replies: []reply{{200, "", carriedQuotaBody}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code < 400 || !strings.Contains(body, `"error"`) || !strings.Contains(body, `"message"`) {
		t.Fatalf("%d %s (asked a %d, b %d times): want an error status and the client's error shape", code, body, a.n, b.n)
	}
	if a.n == 0 || b.n == 0 {
		t.Errorf("asked a %d, b %d times: both members should have been tried", a.n, b.n)
	}
	if strings.Contains(body, `"type":"tokens"`) || strings.Contains(body, `"type":"insufficient_quota"`) {
		t.Errorf("a member's 200 error body went back as the answer: %s", body)
	}
}

// ctypeAnswer serves a 200 with body under ctype; "-" sends it under no
// Content-Type, as some relays do.
type ctypeAnswer struct {
	ctype, body string
	n           int
}

func (a *ctypeAnswer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	a.n++
	if a.ctype == "-" {
		w.Header()["Content-Type"] = nil
	} else if a.ctype != "" {
		w.Header().Set("Content-Type", a.ctype)
	}
	io.WriteString(w, a.body)
}

func ctypeAnswerOn(t *testing.T, id string, proto provider.Protocol, a *ctypeAnswer) {
	t.Helper()
	up := httptest.NewServer(a)
	t.Cleanup(up.Close)
	p := provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Models: []string{"m"}}
	switch proto {
	case provider.Anthropic:
		p.Anthropic = up.URL
	case provider.Responses:
		p.Responses = up.URL
	default:
		p.Chat = up.URL + "/v1"
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
}

// A 200 that carries only an error is read as one whatever type it names:
// text/plain, RFC 7807's application/problem+json and a relay that sends
// no Content-Type at all all fail over (C2).
func TestCarriedErrorBodyFailsOverUnderAnyContentType(t *testing.T) {
	for _, tc := range []struct{ name, ctype string }{
		{"json", "application/json"},
		{"text", "text/plain"},
		{"problem", "application/problem+json"},
		{"none", "-"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			clineRestsCleared(t)
			a := &ctypeAnswer{ctype: tc.ctype, body: carriedTPMBody}
			b := &scripted{replies: []reply{{200, "", chatOK}}}
			ctypeAnswerOn(t, "a", provider.Chat, a)
			scriptedOn(t, "b", provider.Chat, b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || !strings.Contains(body, "hello") || a.n != 1 || b.n != 1 {
				t.Fatalf("a asked %d, b %d: %d %s; want the error read and b's answer", a.n, b.n, code, body)
			}
		})
	}
}

// The same types, nobody left: the agent has the 429, not the member's 200
// with its error body.
func TestCarriedErrorBodyUnderAnyContentTypeWithNoMemberLeftIsAnError(t *testing.T) {
	for _, tc := range []struct{ name, ctype string }{
		{"json", "application/json"},
		{"text", "text/plain"},
		{"problem", "application/problem+json"},
		{"none", "-"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			clineRestsCleared(t)
			a := &ctypeAnswer{ctype: tc.ctype, body: carriedTPMBody}
			ctypeAnswerOn(t, "a", provider.Chat, a)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
			if code != http.StatusTooManyRequests || !strings.Contains(body, "rate_limit_error") ||
				strings.Contains(body, `"type":"tokens"`) {
				t.Fatalf("%d %s: want the 429, not the member's 200 and error body", code, body)
			}
		})
	}
}

// A 200 stream that broke off with monater's TPM error after some of the
// answer rests the account a rate limit's minute, shown as 429, not as
// "200 quota used up".
func TestCarriedStreamErrorRestsAsRate(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	stream := sse(`data: {"id":"c1","object":"chat.completion.chunk","model":"gpt-6.1-sol","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"}}]}`,
		`data: {"error":{"message":"`+carriedTPM+`","type":"tokens","param":null,"code":"rate_limit_exceeded"}}`)
	a := &scripted{replies: []reply{{200, "text/event-stream", stream}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	postAs(t, s, "", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	try := firstTry(t, s)
	if try.Fail != failRate {
		t.Errorf("failed as %q, want %q", try.Fail, failRate)
	}
	if try.Rest == nil || try.Rest.Why != failRate || try.Rest.Status != 429 || time.Until(try.Rest.Until) > 2*time.Minute {
		t.Errorf("rest %+v, want a rate limit's minute at 429", try.Rest)
	}
}

// An Anthropic client's request translated to a chat provider whose 200
// stream is only the TPM error fails that try as a rate limit, not as a
// vendor's 502.
func TestCarriedStreamErrorTranslatedAsRate(t *testing.T) {
	fresh(t)
	clineRestsCleared(t)
	failed := sse(`data: {"error":{"message":"` + carriedTPM + `","type":"tokens","param":null,"code":"rate_limit_exceeded"}}`)
	done := sse(`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`,
		`data: [DONE]`)
	a := &scripted{replies: []reply{{200, "text/event-stream", failed}, {200, "text/event-stream", done}}}
	scriptedOn(t, "a", provider.Chat, a)
	s := New()
	code, body := sendTo(s, "/v1/messages", `{"model":"a/m","max_tokens":16,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") {
		t.Fatalf("%d %s (asked %d times)", code, body, a.n)
	}
	if try := firstTry(t, s); try.Fail != failRate {
		t.Errorf("first try failed as %q, want %q", try.Fail, failRate)
	}
}

// A vendor's own "something went wrong on our side" served under a 200 is
// a transient server error, not an answer: Coarena sent it to zcode's
// group/never-stuck after 5m26s, and the group's next member was never
// asked. The same words at 502 read the same way.
func TestVendorSideErrorCarriedInA200(t *testing.T) {
	body := `{"error":{"message":"Something went wrong on Coarena's side. Try again."}}`
	if got := streamStatus(string(wordsOf([]byte(body)))); got != 529 {
		t.Errorf("streamStatus = %d, want 529", got)
	}
	if got := carriedStatus(http.StatusOK, []byte(body)); got != 529 {
		t.Errorf("carriedStatus = %d, want 529", got)
	}
	if got := failure(http.StatusOK, []byte(body)); got != failOther {
		t.Errorf("failure = %q, want %q", got, failOther)
	}
	if !retryable(529, []byte(body)) {
		t.Error("a 502 is not retryable: the next member would never be asked")
	}
	// a normal answer with the words in it is not an error
	if got := carriedStatus(http.StatusOK, []byte(chatOK)); got != http.StatusOK {
		t.Errorf("an answer's status became %d", got)
	}
}

// A vendor that turns a request away over its modalities fails over: the
// model can't serve it, another member of the group may. Numes answered
// zcode's group/never-stuck 400 "request requires unsupported input or
// output modalities", and the turn ended there instead.
func TestModalityRefusalFailsOver(t *testing.T) {
	body := []byte("Numes: request requires unsupported input or output modalities; change the input or requested output modalities")
	if !retryable(http.StatusBadRequest, body) {
		t.Error("a request turned away over its modalities is not retryable: the next member is never asked")
	}
	if got := failure(http.StatusBadRequest, body); got != failOther {
		t.Errorf("failure = %q, want %q", got, failOther)
	}
	// a plain bad request is not
	if retryable(http.StatusBadRequest, []byte("invalid json in messages")) {
		t.Error("a malformed request became retryable")
	}
}

// A member's own cap on the messages one request holds counts its own: the
// conversation is no fault of that member's, and the next member counts its
// own. Capy answered 400 "messages 最多 200 条" and the turn ended there.
func TestMessageCapRefusedFailsOver(t *testing.T) {
	body := []byte("Capy: messages 最多 200 条")
	if !retryable(http.StatusBadRequest, body) {
		t.Error("a member's message cap is not retryable: the next member is never asked")
	}
	// scnet's pot of money is the account's, not the request's: it rests
	// out of credit, and the next is asked
	fund := []byte("超算互联网: The team's funding limit has reached the maximum")
	if got := failure(http.StatusBadGateway, fund); got != failCredit {
		t.Errorf("failure = %q, want %q", got, failCredit)
	}
	if !retryable(http.StatusBadGateway, fund) {
		t.Error("a funding limit is not retryable: the next member is never asked")
	}
}

// A vendor that takes only text content says so in its own words:
// TeleAgent's "messages.content.type 参数非法，取值范围 ['text']" when the
// request carried a picture. That is the model turning the image away.
func TestTextOnlyContentTypeRefusalIsAnImageRefusal(t *testing.T) {
	body := []byte("TeleAgent: messages.content.type 参数非法，取值范围 ['text']")
	if !imageRefused(http.StatusBadRequest, body) {
		t.Fatal("a text-only content refusal is not read as one")
	}
}
