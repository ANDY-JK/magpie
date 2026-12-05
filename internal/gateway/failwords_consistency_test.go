package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/failwords"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// failureWordCase is one message both readers see: the gateway's failure()
// and the ranking's rankCause. body is what the forwarding path hands
// failure() — the vendor's error body, which for a 429 carries its error
// shape; msg is what the log keeps, the vendor's message alone, and is what
// the ranking reads. wantFail is the gateway's kind, wantOverflow the
// gateway's own overflow verdict (failure() says failOther for one, as the
// serve loop asks overflowed beside it), and wantCause the ranking's.
type failureWordCase struct {
	name         string
	id           string
	status       int
	body         string
	msg          string
	wantFail     string
	wantOverflow bool
	wantCause    string
}

// failureWordCases are the phrasings the two word lists drifted apart on, and
// the neighboring ones they already agreed on. A vendor's maintenance wording
// the gateway knows and the ranking does not marks its provider as failing;
// a plugin's cut read as an upstream failure is charged to the model; a
// conversation too long for the model is the same to both.
var failureWordCases = []failureWordCase{
	{"notice, temporarily unavailable", "fw-notice-temp", 502, "temporarily unavailable", "temporarily unavailable", failNotice, false, "notice"},
	{"notice, the vendor's sentence", "fw-notice-77625", 502, vendorNotice, vendorNotice, failNotice, false, "notice"},
	{"notice, a service upgrading", "fw-notice-upgrade", 502, "The service is upgrading, please try again soon", "The service is upgrading, please try again soon", failNotice, false, "notice"},
	// a 429 can carry a vendor's maintenance wording too: the ranking reads
	// the notice words before a bare rate limit, and the gateway must not
	// charge the account for it. A plain rate limit under 429 stays one.
	// The body is the shape a 429 arrives in: its type is
	// "rate_limit_error" whatever the message says (writeErrorSaid writes
	// that for magpie's own answers, and vendors do too), while the log
	// keeps the message alone.
	{"notice, a 429 maintenance", "fw-notice-429", 429, `{"error":{"message":"temporarily unavailable","type":"rate_limit_error"}}`, "temporarily unavailable", failNotice, false, "notice"},
	// a maintenance notice that also says when the vendor is back is still
	// the notice to both readers, not the account's rate limit; a rate
	// limit that says the same is still the rate limit
	{"notice, a 429 upgrade with a wait", "fw-notice-429-wait", 429, `{"error":{"message":"The service is upgrading, please try again in 1 minute","type":"rate_limit_error"}}`, "The service is upgrading, please try again in 1 minute", failNotice, false, "notice"},
	{"rate, a 429 rate limit with a wait", "fw-rate-429-wait", 429, `{"error":{"message":"rate limit exceeded, please try again in 1 minute","type":"rate_limit_error"}}`, "rate limit exceeded, please try again in 1 minute", failRate, false, "rate_limit"},
	{"rate, a plain 429", "fw-rate-429", 429, `{"error":{"message":"rate limit exceeded","type":"rate_limit_error"}}`, "rate limit exceeded", failRate, false, "rate_limit"},
	{"cut, a cut-short tool call", "fw-cut-trae", 502, "Trae CN: the model's tool call, written as text, was cut short; it is not sent on as the answer", "Trae CN: the model's tool call, written as text, was cut short; it is not sent on as the answer", failCut, false, "cut"},
	{"cut, a nameless tool call", "fw-cut-qoder", 502, "the model's native tool call has no name; it is not sent on as a tool", "the model's native tool call has no name; it is not sent on as a tool", failCut, false, "cut"},
	{"cut, a tool call written as text", "fw-cut-orca", 502, "OrcaTerm: the model wrote a tool call as text; OrcaTerm was sent no tools, so it can't be run, and it is not sent on as the answer", "OrcaTerm: the model wrote a tool call as text; OrcaTerm was sent no tools, so it can't be run, and it is not sent on as the answer", failCut, false, "cut"},
	{"cut, the stable code", "fw-cut-code", 502, `{"error":{"message":"something","code":"text_tool_call"}}`, `{"error":{"message":"something","code":"text_tool_call"}}`, failCut, false, "cut"},
	{"overflow, context_length_exceeded", "fw-over-context", 400, "context_length_exceeded", "context_length_exceeded", failOther, true, "overflow"},
	{"overflow, prompt too long", "fw-over-prompt", 400, "prompt is too long: 200000 tokens > 100000 maximum", "prompt is too long: 200000 tokens > 100000 maximum", failOther, true, "overflow"},
	{"overflow, model token limit", "fw-over-kimi", 400, "exceeded model token limit", "exceeded model token limit", failOther, true, "overflow"},
	{"overflow, Chinese content too long", "fw-over-zh", 400, "内容太长了，请精简输入或开启新对话", "内容太长了，请精简输入或开启新对话", failOther, true, "overflow"},
	{"overflow, input tokens exceed the limit", "fw-over-input", 400, "Input token exceed the limit", "Input token exceed the limit", failOther, true, "overflow"},
}

// TestRankCauseAgreesWithFailure holds the gateway's reading of a message and
// the ranking's together: a plugin's cut, a vendor's maintenance notice and a
// conversation too long for the model must be the same failure to both, or a
// provider is penalized (or spared) by which page the message is read on. The
// ranking is read through Rank, its real caller, so this covers rankCause as
// the Usage page sees it.
func TestRankCauseAgreesWithFailure(t *testing.T) {
	fresh(t)
	now := time.Now()
	for _, c := range failureWordCases {
		if err := provider.Save(provider.Provider{ID: c.id, Name: c.id, Key: "k-" + c.id, Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < usageapi.RankMinCalls; i++ {
			usage.Append(usage.Record{
				Time: now, Agent: "codex", Provider: c.id, Model: "m",
				Input: 100, Output: 50, Status: c.status, Error: c.msg,
			})
		}
	}
	ranks := usageapi.Rank(usage.All, provider.All(), time.Local)
	for _, c := range failureWordCases {
		t.Run(c.name, func(t *testing.T) {
			if got := failure(c.status, []byte(c.body)); got != c.wantFail {
				t.Fatalf("failure(%d, %q) = %s, want %s", c.status, c.body, got, c.wantFail)
			}
			if got := overflowed(c.status, []byte(c.body)); got != c.wantOverflow {
				t.Fatalf("overflowed(%d, %q) = %v, want %v", c.status, c.body, got, c.wantOverflow)
			}
			var entry *usageapi.RankEntry
			for i := range ranks.Providers {
				if ranks.Providers[i].ID == c.id {
					entry = &ranks.Providers[i]
					break
				}
			}
			if entry == nil {
				t.Fatalf("%s is not ranked: %+v", c.id, ranks.Providers)
			}
			keys := make([]string, 0, len(entry.Causes))
			for _, cause := range entry.Causes {
				keys = append(keys, cause.Key)
			}
			for _, key := range keys {
				if key == c.wantCause {
					return
				}
			}
			t.Fatalf("rankCause(%d, %q) = %v, want %s", c.status, c.msg, keys, c.wantCause)
		})
	}
}

// A 429's wait alone is the wait it is, not a vendor notice: only the
// maintenance wording makes one. The ranking has no word for a bare wait, so
// this side is held by the gateway alone.
func TestABareWaitUnderA429IsARateLimit(t *testing.T) {
	if got := failure(429, []byte("please try again in 1 minute")); got != failRate {
		t.Fatalf("failure(429, a bare wait) = %s, want %s", got, failRate)
	}
}

// The gateway still keeps its own tooLong/overflowed beside failwords (this
// change is not the one that moves gateway.go's copy); this holds the two to
// the same answer so a word added to one is not silently missing from the
// other.
func TestOverflowWordsAgreeWithTheGateway(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		msg    string
	}{
		{"context_length_exceeded", 400, "context_length_exceeded"},
		{"prompt too long", 400, "prompt is too long: 200000 tokens > 100000 maximum"},
		{"model token limit", 400, "exceeded model token limit"},
		{"Chinese content too long", 400, "内容太长了，请精简输入或开启新对话"},
		{"input tokens exceed the limit", 400, "Input token exceed the limit"},
		{"context window full", 400, "context window is full"},
		{"a 413 byte cap", 413, "request body too large"},
		{"a 422", 422, "maximum context length is 128000 tokens"},
		{"the reply's max_tokens", 400, "max_tokens exceeds the maximum"},
		{"a rate limit", 429, "too many tokens, please wait"},
		{"a rate limit under 400", 400, "rate limit reached"},
		{"a server error", 500, "context length exceeded"},
	} {
		t.Run(c.name, func(t *testing.T) {
			gateway := overflowed(c.status, []byte(c.msg))
			shared := failwords.Overflow(c.status, c.msg)
			if gateway != shared {
				t.Fatalf("overflowed(%d, %q) = %v, failwords.Overflow = %v", c.status, c.msg, gateway, shared)
			}
		})
	}
}

// A 429's maintenance notice, in the body the forwarding path actually
// hands failure(): every 429 magpie answers with is typed
// "rate_limit_error" by writeErrorSaid, and vendors' 429 bodies are mostly
// typed so too. The bare-message cases above are what the log keeps; the
// forwarding path sees the type, and the notice must still be the notice —
// the account is neither charged nor rested for the vendor's upgrade.
func TestA429MaintenanceNoticeInTheBodyItArrivedIn(t *testing.T) {
	fresh(t)
	const said = "The service is upgrading, please try again in 1 minute"
	bodies := []string{
		`{"error":{"message":"` + said + `","type":"rate_limit_error"}}`,
		`{"type":"error","error":{"type":"rate_limit_error","message":"` + said + `"}}`,
	}
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		rec := httptest.NewRecorder()
		writeError(rec, proto, 429, said)
		bodies = append(bodies, rec.Body.String())
	}
	for _, body := range bodies {
		if got := failure(429, []byte(body)); got != failNotice {
			t.Fatalf("failure(429, %s) = %s, want %s", body, got, failNotice)
		}
		c := candidate{p: provider.Provider{ID: "notice", Key: "k"}, model: "m", rest: "notice"}
		r := (&Server{}).restAfter(c, 429, http.Header{}, []byte(body))
		if r.Why != failNotice || r.By != "off" || r.Until.After(time.Now()) {
			t.Fatalf("restAfter(429, %s) = %+v, want the notice, no rest", body, r)
		}
		if rest, ok := restOf(c.restKey()); ok {
			t.Fatalf("restAfter(429, %s) rested the account: %+v", body, rest)
		}
	}
	// a rate limit that names itself in the same type is still the rate
	// limit, and rests as one
	rate := `{"error":{"message":"rate limit exceeded","type":"rate_limit_error"}}`
	if got := failure(429, []byte(rate)); got != failRate {
		t.Fatalf("failure(429, %s) = %s, want %s", rate, got, failRate)
	}
}

// A 429 maintenance notice in the serve path charges no member and is not
// asked of the same one again: the vendor is upgrading, so the next member
// is asked at once, and the notice's member rests nowhere.
func TestA429MaintenanceNoticeDoesNotRestTheMember(t *testing.T) {
	fresh(t)
	notice := `{"error":{"message":"The service is upgrading, please try again in 1 minute","type":"rate_limit_error"}}`
	a := &scripted{replies: []reply{{429, "", notice}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusOK || !strings.Contains(body, "hello") {
		t.Fatalf("the next member didn't answer: %d %s", code, body)
	}
	if a.n != 1 || b.n != 1 {
		t.Fatalf("asked a %d, b %d; want the notice to go to the next member, not be re-asked", a.n, b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 {
		t.Fatalf("tries: %+v, want a's notice, then b", r.Tries)
	}
	if r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("try 0: %+v, want a notice with no rest", r.Tries[0])
	}
	if rest, ok := restOf("a"); ok {
		t.Fatalf("the notice rested a: %+v", rest)
	}
}

// The same notice in the body the forwarding path actually sees when magpie
// itself wrote it — writeErrorSaid types every 429 "rate_limit_error" and
// appends its retry hint — is no rate limit of the account's in the serve
// path either. This is the body the review's probe used: the account is not
// rested, and the request goes to the next member without asking the same
// one again.
func TestA429MaintenanceNoticeMagpieWroteServesOn(t *testing.T) {
	fresh(t)
	const said = "The service is upgrading, please try again in 1 minute"
	rec := httptest.NewRecorder()
	writeError(rec, provider.Chat, 429, said)
	notice := rec.Body.String()
	if !strings.Contains(notice, `"type":"rate_limit_error"`) || !strings.Contains(notice, "upgrading") {
		t.Fatalf("writeError wrote %s; want the 429 shape the probe used", notice)
	}
	a := &scripted{replies: []reply{{429, "", notice}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusOK || !strings.Contains(body, "hello") {
		t.Fatalf("the next member didn't answer: %d %s", code, body)
	}
	if a.n != 1 || b.n != 1 {
		t.Fatalf("asked a %d, b %d; want the 429 notice to go to the next member, not back to a", a.n, b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 2 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v, want a's notice with no rest, then b", r.Tries)
	}
	if rest, ok := restOf("a"); ok {
		t.Fatalf("the notice rested a: %+v", rest)
	}
}
