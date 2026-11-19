package gateway

import (
	"bytes"
	"cmp"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Claude's refusal with what its classifier said of it, streamed and
// whole, as Anthropic ends a turn its safety filter stopped before
// anything was said (DD on Discord).
var (
	anthropicRefusalDetailed = strings.Replace(anthropicRefusal, `"stop_reason":"refusal","stop_sequence":null}`,
		`"stop_reason":"refusal","stop_sequence":null,"stop_details":{"type":"refusal","category":"cyber","explanation":"flagged"}}`, 1)
	anthropicRefusalWhole = `{"id":"m1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":"refusal","stop_sequence":null,"stop_details":{"type":"refusal","category":"cyber","explanation":"flagged"},"usage":{"input_tokens":3,"output_tokens":2}}`
	anthropicAnswerWhole  = `{"id":"m2","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"from b"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":4}}`
)

// refusalRetries sets Settings' RefusalRetries for the test.
func refusalRetries(t *testing.T, n int) {
	t.Helper()
	s := settings.Load()
	s.RefusalRetries = &n
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// keyedClaude is a keyed Anthropic provider "a" with keys k1, k2, k3 in
// order, the ones in refusing answering every turn with Claude's refusal,
// the others with "from b"; it returns the keys asked, in order.
func keyedClaude(t *testing.T, refusing ...string) *[]string {
	t.Helper()
	var keys []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		k := cmp.Or(r.Header.Get("x-api-key"), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		keys = append(keys, k)
		refuse := false
		for _, x := range refusing {
			refuse = refuse || x == k
		}
		if !strings.Contains(string(b), `"stream":true`) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, map[bool]string{true: anthropicRefusalWhole, false: anthropicAnswerWhole}[refuse])
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, map[bool]string{true: anthropicRefusalDetailed, false: anthropicAnswer}[refuse])
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Models: []string{"m"}, Anthropic: up.URL, Routing: provider.Ordered,
		Key: "k1", Keys: []provider.KeyAccount{{Key: "k2"}, {Key: "k3"}}}); err != nil {
		t.Fatal(err)
	}
	return &keys
}

// handedBack says body is Claude's refusal as the vendor said it, to an
// agent on Anthropic's Messages API: what Claude Code switches to its
// fallback model on, not magpie's 400.
func handedBack(code int, body string) bool {
	return code == 200 && strings.Contains(body, `"stop_reason":"refusal"`) && strings.Contains(body, `"category":"cyber"`) &&
		!strings.Contains(body, "refused this request")
}

const messagesAsk = `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`

// With RefusalRetries 0, a keyed Anthropic provider's refusal goes to
// Claude Code as Anthropic said it, streamed or whole, with its other keys
// never asked and the key that refused not set aside (DD on Discord: magpie
// moved on through the accounts and answered 400, so Claude Code never
// switched to its fallback model as it does on Anthropic's own API).
func TestRefusalRetriesNoneHandsClaudeCodeTheRefusal(t *testing.T) {
	for _, stream := range []bool{true, false} {
		fresh(t)
		refusalRetries(t, 0)
		keys := keyedClaude(t, "k1", "k2", "k3")
		s := New()
		ask := messagesAsk
		if !stream {
			ask = strings.Replace(ask, `"stream":true,`, "", 1)
		}
		code, body := sendTo(s, "/v1/messages", ask)
		if !handedBack(code, body) || strings.Join(*keys, ",") != "k1" {
			t.Fatalf("stream %v: status %d: %s (keys %v)", stream, code, body, *keys)
		}
		r := lastRoute(s)
		if len(r.Tries) != 1 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
			t.Fatalf("stream %v: tries: %+v", stream, r.Tries)
		}
		if _, ok := restOf("a"); ok {
			t.Fatalf("stream %v: a set aside by a refusal", stream)
		}
	}
}

// RefusalRetries counts the tries after the first refusal: at 1, two keys
// of three are asked; unset, as by default, every one is (#248), and the
// one that answers is what the agent gets.
func TestRefusalRetriesCountsTheTries(t *testing.T) {
	fresh(t)
	refusalRetries(t, 1)
	keys := keyedClaude(t, "k1", "k2", "k3")
	code, body := sendTo(New(), "/v1/messages", messagesAsk)
	if !handedBack(code, body) || strings.Join(*keys, ",") != "k1,k2" {
		t.Fatalf("status %d: %s (keys %v)", code, body, *keys)
	}

	fresh(t)
	keys = keyedClaude(t, "k1", "k2")
	code, body = sendTo(New(), "/v1/messages", messagesAsk)
	if code != 200 || !strings.Contains(body, "from b") || strings.Join(*keys, ",") != "k1,k2,k3" {
		t.Fatalf("unset: status %d: %s (keys %v)", code, body, *keys)
	}

	// nobody left by default either: the vendor's refusal, every key asked
	fresh(t)
	keys = keyedClaude(t, "k1", "k2", "k3")
	code, body = sendTo(New(), "/v1/messages", messagesAsk)
	if !handedBack(code, body) || strings.Join(*keys, ",") != "k1,k2,k3" {
		t.Fatalf("unset, all refusing: status %d: %s (keys %v)", code, body, *keys)
	}
}

// Codex, on the Responses API, is still told a refusal with nobody left as
// a 400 it doesn't ask again for (#248): an empty reply that looks whole
// it would ask for again and again. RefusalRetries holds for it as well.
func TestRefusalRetriesCodexStillTold400(t *testing.T) {
	fresh(t)
	refusalRetries(t, 0)
	keys := keyedClaude(t, "k1")
	code, body := sendTo(New(), "/v1/responses", `{"model":"a/m","stream":true,"input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}]}`)
	if code != 400 || !strings.Contains(body, "refused this request") || strings.Join(*keys, ",") != "k1" {
		t.Fatalf("status %d: %s (keys %v)", code, body, *keys)
	}
}

// A routing group whose first member refuses: at RefusalRetries 0 the next
// member, another model, isn't asked and Claude Code has the refusal, to
// switch to the fallback model it was set up with; unset, the next member
// answers (#248).
func TestRefusalRetriesGroup(t *testing.T) {
	for _, none := range []bool{true, false} {
		fresh(t)
		if none {
			refusalRetries(t, 0)
		}
		a := &scripted{replies: []reply{{200, "text/event-stream", anthropicRefusalDetailed}}}
		b := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
		scriptedOn(t, "a", provider.Anthropic, a)
		scriptedOn(t, "b", provider.Anthropic, b)
		refusalGroup(t, "a/m", "b/m")
		s := New()
		code, body := sendTo(s, "/v1/messages", strings.Replace(messagesAsk, "a/m", "group/g", 1))
		if none && (!handedBack(code, body) || a.n != 1 || b.n != 0) {
			t.Fatalf("none: status %d: %s (a %d, b %d)", code, body, a.n, b.n)
		}
		if !none && (code != 200 || !strings.Contains(body, "from b") || a.n != 1 || b.n != 1) {
			t.Fatalf("unset: status %d: %s (a %d, b %d)", code, body, a.n, b.n)
		}
		if r := lastRoute(s); r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
			t.Fatalf("none %v: tries: %+v", none, r.Tries)
		}
	}
}

// A Claude subscription served through the claude CLI: at RefusalRetries 0
// the spare account isn't asked, and Claude Code has the refusal with its
// classifier's category, streamed and whole.
func TestRefusalRetriesClaudeSubscription(t *testing.T) {
	log := claudeSubscriptionRefusing(t)
	refusalRetries(t, 0)
	s := New()
	for _, ask := range []string{
		`{"model":"claude/claude-sonnet-5","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"ping"}]}`,
		`{"model":"claude/claude-sonnet-5","max_tokens":50,"messages":[{"role":"user","content":"ping again"}]}`,
	} {
		os.Remove(log)
		code, body := sendTo(s, "/v1/messages", ask)
		b, _ := os.ReadFile(log)
		if !handedBack(code, body) || strings.Join(strings.Fields(string(b)), ",") != "own" {
			t.Fatalf("%s: status %d: %s (runs %q)", ask, code, body, b)
		}
		r := lastRoute(s)
		if len(r.Tries) != 1 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
			t.Fatalf("tries: %+v", r.Tries)
		}
	}
}

// Every hand-on a refusal causes is one line in the log, cap probe's way:
// the provider, the model, what the reply named as its model, the try's
// ordinal — the record a run read after the fact has of what the retries
// cost. RefusalRetries 1 with every key refusing hands on once, so one
// line, and the refusal that ends the request logs none.
func TestRefusalRetriesLogTheHandOn(t *testing.T) {
	fresh(t)
	refusalRetries(t, 1)
	keys := keyedClaude(t, "k1", "k2", "k3")
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })
	code, body := sendTo(New(), "/v1/messages", messagesAsk)
	log.SetOutput(old)
	if !handedBack(code, body) || strings.Join(*keys, ",") != "k1,k2" {
		t.Fatalf("status %d: %s (keys %v)", code, body, *keys)
	}
	var lines []string
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "refusal retry:") {
			lines = append(lines, line)
		}
	}
	// the refusal still names its model in the fixture's reply, so the
	// line says what it served, and the hand-on is the first try's
	if len(lines) != 1 || !strings.Contains(lines[0], `refusal retry: a/m served "m", try 1 handed on`) {
		t.Fatalf("the log has %d refusal-retry lines, want the one hand-on's: %q", len(lines), lines)
	}
}

// A refusal is the day's count of the seat it refused (scoreRefused, the
// process's refusals24h), never a failure of it: the hand-on's and the
// one that ends the request count, nothing rests, no attempt is noted.
func TestRefusalRetriesCountInTheDayCounters(t *testing.T) {
	fresh(t)
	resetScores()       // the total is the counters' whole: this test's own
	defer resetScores() // the package's tests share the counters' provider ids
	refusalRetries(t, 1)
	keys := keyedClaude(t, "k1", "k2", "k3")
	code, body := sendTo(New(), "/v1/messages", messagesAsk)
	if !handedBack(code, body) || strings.Join(*keys, ",") != "k1,k2" {
		t.Fatalf("status %d: %s (keys %v)", code, body, *keys)
	}
	if got := ProcessNow().Refusals24h; got != 2 {
		t.Fatalf("the day says %d refusals, want 2: the hand-on's and the one that ended the request", got)
	}
	scoreCounters.Lock()
	counts := make(map[string]scoreCounter, len(scoreCounters.m))
	for k, c := range scoreCounters.m {
		counts[k] = c
	}
	scoreCounters.Unlock()
	// each key's own seat kept the refusal it took: the hand-on's on the
	// first's, the one that ended the request on the second's
	if len(counts) != 2 {
		t.Fatalf("the day keeps %v, want the two keys' seats", counts)
	}
	for k, c := range counts {
		if c.refusals != 1 || c.fails != 0 || c.attempts != 0 {
			t.Fatalf("%s's counter says %+v, want the one refusal and nothing failed", k, c)
		}
	}
	if _, ok := restOf("a"); ok {
		t.Fatal("a refusal rested the seat")
	}
}

// With RefusalRetries 0, the keys behind the one that refused are
// abandoned untried, and their rows in the route say why
// (Weighed.RefusalStop, refusalStopRetries): the Routing page's row and
// story tell why they never got a try. The one that was tried carries no
// mark.
func TestRefusalRetriesMarkTheSeatsTheyAbandon(t *testing.T) {
	fresh(t)
	refusalRetries(t, 0)
	keys := keyedClaude(t, "k1")
	s := New()
	code, body := sendTo(s, "/v1/messages", messagesAsk)
	if !handedBack(code, body) || strings.Join(*keys, ",") != "k1" {
		t.Fatalf("status %d: %s (keys %v)", code, body, *keys)
	}
	r := lastRoute(s)
	if len(r.Tries) != 1 || r.Tries[0].Fail != failRefused {
		t.Fatalf("tries: %+v", r.Tries)
	}
	marked, unmarked := 0, 0
	for _, w := range r.Order {
		if w.ID == r.Tries[0].ID && w.Model == r.Tries[0].Model {
			if w.RefusalStop != "" {
				t.Fatalf("the tried seat says %q, want no mark", w.RefusalStop)
			}
			unmarked++
			continue
		}
		if w.RefusalStop != refusalStopRetries {
			t.Fatalf("%s/%s says %q, want %q", w.ID, w.Model, w.RefusalStop, refusalStopRetries)
		}
		marked++
	}
	if marked != 2 || unmarked != 1 {
		t.Fatalf("marked %d, unmarked %d, want the two abandoned and the one tried (order %+v)", marked, unmarked, r.Order)
	}
}
