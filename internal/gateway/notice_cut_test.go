package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A notice is not a reply even when every member answers with it: the last
// one's held notice must not go out as the stream's 200 answer. Magpie says
// the failure instead, and nobody rests.
func TestAllMembersAnswerWithANotice(t *testing.T) {
	for _, tc := range []struct {
		name    string
		members int
	}{
		{"single", 1},
		{"group", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", streamNotice}}}
			scriptedOn(t, "a", provider.Chat, a)
			model := "a/m"
			var b *scripted
			if tc.members > 1 {
				b = &scripted{replies: []reply{{200, "text/event-stream", streamNotice}}}
				scriptedOn(t, "b", provider.Chat, b)
				refusalGroup(t, "a/m", "b/m")
				model = "group/g"
			}
			s := New()
			code, body := postAs(t, s, "", `{"model":"`+model+`","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
			if code == 200 {
				t.Fatalf("a notice went out as the stream's answer: %d %s", code, body)
			}
			if strings.Contains(body, `"content":"`+vendorNotice) || !strings.Contains(body, "updating") {
				t.Fatalf("%d %s; want the notice told as an error, not the reply", code, body)
			}
			if tc.members == 1 {
				if a.n != 3 {
					t.Fatalf("the only member was asked %d times; want the notice re-asked until the turn fails", a.n)
				}
			} else if a.n != 2 || b.n != 3 {
				t.Fatalf("a asked %d, b %d; want the notice re-asked once, then b until the turn fails", a.n, b.n)
			}
			if s.resting("a") || s.resting("b") {
				t.Fatalf("nobody rests for a notice: a %v, b %v", s.resting("a"), s.resting("b"))
			}
			r := s.trace.routes[len(s.trace.routes)-1]
			if len(r.Tries) == 0 {
				t.Fatal("no try recorded")
			}
			for i, try := range r.Tries {
				if try.Fail != failNotice || try.Rest != nil {
					t.Fatalf("try %d: %+v; want failNotice and no rest", i, try)
				}
			}
		})
	}
}

// noticeInOneWrite streams the answer's first words and the notice in the
// same write, as a relay that packs its events does.
type noticeInOneWrite struct {
	answer string
	notice string
}

func (u *noticeInOneWrite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, sse(
		`data: `+chatText("m", u.answer),
		`data: `+chatText("m", u.notice),
		`data: `+chatStop("m"),
		`data: [DONE]`))
}

// The notice may arrive in the same write as the answer's first words: it
// still may not go out with them.
func TestNoticeInTheSameWriteAsTheAnswer(t *testing.T) {
	fresh(t)
	up := &noticeInOneWrite{answer: "The answer begins here.", notice: vendorNotice}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")

	s := New()
	_, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if !strings.Contains(body, up.answer) {
		t.Fatalf("the answer's first words aren't there: %s", body)
	}
	if strings.Contains(body, `"content":"`+vendorNotice) {
		t.Fatalf("the notice was handed on with the answer: %s", body)
	}
	if !strings.Contains(body, `"error"`) || !strings.Contains(body, "updating") {
		t.Fatalf("the notice didn't end the turn with an error: %s", body)
	}
	if b.n != 0 {
		t.Fatalf("the next member was asked %d times after the answer began", b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 1 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v; want one failNotice, no rest", r.Tries)
	}
}

// noticeAfterAnswer streams one normal answer chunk, waits until the agent
// has it, then writes the vendor's maintenance notice into the same stream.
type noticeAfterAnswer struct {
	answer string
	notice string
	goOn   chan struct{}
}

func (u *noticeAfterAnswer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, sse(`data: `+chatText("m", u.answer)))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	<-u.goOn
	io.WriteString(w, sse(`data: `+chatText("m", u.notice), `data: `+chatStop("m"), `data: [DONE]`))
}

// firstWriteRecorder says when the first write reached the agent, so the
// notice is only sent after the answer before it has gone out.
type firstWriteRecorder struct {
	*httptest.ResponseRecorder
	once  sync.Once
	wrote chan struct{}
}

func (r *firstWriteRecorder) Write(b []byte) (int, error) {
	n, err := r.ResponseRecorder.Write(b)
	if n > 0 {
		r.once.Do(func() { close(r.wrote) })
	}
	return n, err
}

func (r *firstWriteRecorder) Flush() { r.ResponseRecorder.Flush() }

// A notice after the answer has begun is not the rest of the answer: what
// came before it goes, then the stream's error ends the turn. Nobody asks
// the next member after the agent has the answer's beginning.
func TestNoticeAfterAnAnswerEndsTheTurn(t *testing.T) {
	fresh(t)
	up := &noticeAfterAnswer{answer: "The answer begins here.", notice: vendorNotice, goOn: make(chan struct{})}
	done := make(chan struct{})
	// A failed assertion below must not leave the handler waiting on goOn
	// while srv.Close waits for it, nor the gateway's goroutine writing
	// after the test: open the gate, then wait for it to end.
	defer func() {
		select {
		case <-up.goOn:
		default:
			close(up.goOn)
		}
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}()
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")

	s := New()
	rec := &firstWriteRecorder{ResponseRecorder: httptest.NewRecorder(), wrote: make(chan struct{})}
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	go func() {
		s.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-rec.wrote:
	case <-time.After(5 * time.Second):
		t.Fatal("the answer before the notice never reached the agent")
	}
	close(up.goOn)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end after the notice")
	}

	body := rec.Body.String()
	if !strings.Contains(body, up.answer) {
		t.Fatalf("the answer before the notice isn't there: %s", body)
	}
	if strings.Contains(body, `"content":"`+vendorNotice) {
		t.Fatalf("the notice was handed on as the answer: %s", body)
	}
	if !strings.Contains(body, `"error"`) || !strings.Contains(body, "updating") {
		t.Fatalf("the notice didn't end the turn with an error: %s", body)
	}
	if b.n != 0 {
		t.Fatalf("the next member was asked %d times after the answer began", b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 1 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v; want one failNotice, no rest", r.Tries)
	}
}

// A stream's last event needn't end in the blank line that ends an event:
// a vendor may close right after writing it. A notice written that way is
// still a notice — it may not go to the agent as the answer's tail, and
// the turn still ends with the stream's error.
func TestUnterminatedNoticeAfterAnAnswerEndsTheTurn(t *testing.T) {
	fresh(t)
	const answer = "The answer begins here."
	up := &midStreamNotice{
		first: sse(`data: ` + chatText("m", answer)),
		rest:  `data: ` + chatText("m", vendorNotice), // no blank line after it
		goOn:  make(chan struct{}),
	}
	done := make(chan struct{})
	defer func() {
		select {
		case <-up.goOn:
		default:
			close(up.goOn)
		}
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}()
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")

	s := New()
	rec := &firstWriteRecorder{ResponseRecorder: httptest.NewRecorder(), wrote: make(chan struct{})}
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	go func() {
		s.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-rec.wrote:
	case <-time.After(5 * time.Second):
		t.Fatal("the answer before the notice never reached the agent")
	}
	close(up.goOn)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end after the notice")
	}

	body := rec.Body.String()
	if !strings.Contains(body, answer) {
		t.Fatalf("the answer before the notice isn't there: %s", body)
	}
	if strings.Contains(body, `"content":"`+vendorNotice) {
		t.Fatalf("the unfinished notice was handed on as the answer: %s", body)
	}
	if !strings.Contains(body, `"error"`) || !strings.Contains(body, "updating") {
		t.Fatalf("the notice didn't end the turn with an error: %s", body)
	}
	if b.n != 0 {
		t.Fatalf("the next member was asked %d times after the answer began", b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 1 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v; want one failNotice, no rest", r.Tries)
	}
}

// A stream can end on its only event, the vendor's notice, without the
// blank line that ends an event: the hold never read it, and the try must
// still fail as a notice — asked again, then the next member — rather than
// hand the notice to the agent as the answer's tail.
func TestUnterminatedNoticeBeforeAnAnswerFailsOver(t *testing.T) {
	fresh(t)
	// no blank line after the event: the stream ends inside it
	a := &scripted{replies: []reply{{200, "text/event-stream", `data: ` + chatText("m", vendorNotice)}}}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")

	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from b") || strings.Contains(body, vendorNotice) {
		t.Fatalf("%d %s (a %d, b %d); want the notice failed over, not handed on", code, body, a.n, b.n)
	}
	if a.n != 2 || b.n != 1 {
		t.Fatalf("a asked %d, b %d; want the notice re-asked once, then b", a.n, b.n)
	}
	if s.resting("a") || s.resting("b") {
		t.Fatalf("nobody rests for a notice: a %v, b %v", s.resting("a"), s.resting("b"))
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) < 2 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v; want the first a's failNotice, no rest", r.Tries)
	}
}

// midStreamNotice answers with first, waits until the agent has it, then
// says rest: the answer's beginning, followed by the vendor's maintenance
// notice in the protocol's own event shape.
type midStreamNotice struct {
	first string
	rest  string
	goOn  chan struct{}
}

func (u *midStreamNotice) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, u.first)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	<-u.goOn
	io.WriteString(w, u.rest)
}

// A vendor's maintenance notice split across two text deltas after the
// answer began is one notice: their sum is read, none of it reaches the
// agent, and the turn ends with the stream's error.
func TestMidAnswerSplitNoticeIsCaught(t *testing.T) {
	fresh(t)
	const answer = "The answer begins here."
	parts := splitNoticeCases[0].parts // Chat's split
	up := &midStreamNotice{
		first: sse(`data: ` + chatText("m", answer)),
		rest:  sse(`data: `+chatText("m", parts[0]), `data: `+chatText("m", parts[1]), `data: `+chatStop("m"), `data: [DONE]`),
		goOn:  make(chan struct{}),
	}
	done := make(chan struct{})
	defer func() {
		select {
		case <-up.goOn:
		default:
			close(up.goOn)
		}
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}()
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")

	s := New()
	rec := &firstWriteRecorder{ResponseRecorder: httptest.NewRecorder(), wrote: make(chan struct{})}
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	go func() {
		s.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-rec.wrote:
	case <-time.After(5 * time.Second):
		t.Fatal("the answer before the notice never reached the agent")
	}
	close(up.goOn)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end after the split notice")
	}

	body := rec.Body.String()
	if !strings.Contains(body, answer) {
		t.Fatalf("the answer before the notice isn't there: %s", body)
	}
	if strings.Contains(body, `"content":"`+parts[0]) || strings.Contains(body, `"content":"`+parts[1]) {
		t.Fatalf("the split notice went to the agent as the answer: %s", body)
	}
	if !strings.Contains(body, `"error"`) || !strings.Contains(body, "updating") {
		t.Fatalf("the split notice didn't end the turn with an error: %s", body)
	}
	if b.n != 0 {
		t.Fatalf("the next member was asked %d times after the answer began", b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 1 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v; want one failNotice, no rest", r.Tries)
	}
}

// The notice may follow the answer's words inside the same text delta: the
// delta is read to its tail, the notice is not handed on, and the turn ends
// with the stream's error.
func TestMidAnswerNoticeInOneDeltaIsCaught(t *testing.T) {
	fresh(t)
	const answer = "The answer begins here."
	delta := "The answer goes on. " + vendorNotice
	up := &midStreamNotice{
		first: sse(`data: ` + chatText("m", answer)),
		rest:  sse(`data: `+chatText("m", delta), `data: `+chatStop("m"), `data: [DONE]`),
		goOn:  make(chan struct{}),
	}
	done := make(chan struct{})
	defer func() {
		select {
		case <-up.goOn:
		default:
			close(up.goOn)
		}
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}()
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")

	s := New()
	rec := &firstWriteRecorder{ResponseRecorder: httptest.NewRecorder(), wrote: make(chan struct{})}
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	go func() {
		s.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-rec.wrote:
	case <-time.After(5 * time.Second):
		t.Fatal("the answer before the notice never reached the agent")
	}
	close(up.goOn)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end after the notice in the delta")
	}

	body := rec.Body.String()
	if !strings.Contains(body, answer) {
		t.Fatalf("the answer before the notice isn't there: %s", body)
	}
	if strings.Contains(body, `"content":"The answer goes on.`) {
		t.Fatalf("the notice went to the agent inside the delta: %s", body)
	}
	if !strings.Contains(body, `"error"`) || !strings.Contains(body, "updating") {
		t.Fatalf("the notice didn't end the turn with an error: %s", body)
	}
	if b.n != 0 {
		t.Fatalf("the next member was asked %d times after the answer began", b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 1 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v; want one failNotice, no rest", r.Tries)
	}
}

// A notice split across deltas and followed by more of the same reply is a
// reply after all: the answer after it is let through with the notice, as
// the held path's is (noticeSoFar), and the turn does not fail.
func TestMidAnswerNoticeThenAnswerGoesThrough(t *testing.T) {
	fresh(t)
	const answer = "The answer begins here."
	const after = "from the same member"
	parts := splitNoticeCases[0].parts // Chat's split
	up := &midStreamNotice{
		first: sse(`data: ` + chatText("m", answer)),
		rest:  sse(`data: `+chatText("m", parts[0]), `data: `+chatText("m", parts[1]), `data: `+chatText("m", after), `data: `+chatStop("m"), `data: [DONE]`),
		goOn:  make(chan struct{}),
	}
	done := make(chan struct{})
	defer func() {
		select {
		case <-up.goOn:
		default:
			close(up.goOn)
		}
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}()
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")

	s := New()
	rec := &firstWriteRecorder{ResponseRecorder: httptest.NewRecorder(), wrote: make(chan struct{})}
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	go func() {
		s.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-rec.wrote:
	case <-time.After(5 * time.Second):
		t.Fatal("the answer before the notice never reached the agent")
	}
	close(up.goOn)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end after the notice and the answer")
	}

	body := rec.Body.String()
	if !strings.Contains(body, answer) || !strings.Contains(body, after) {
		t.Fatalf("the answer isn't there whole: %s", body)
	}
	if !strings.Contains(body, `"content":"`+parts[0]) || !strings.Contains(body, `"content":"`+parts[1]) {
		t.Fatalf("the notice before an answer was not let through with it: %s", body)
	}
	if strings.Contains(body, `"error"`) {
		t.Fatalf("an answer after the notice failed the turn: %s", body)
	}
	if b.n != 0 {
		t.Fatalf("the next member was asked %d times for an answer", b.n)
	}
	// a notice held provisionally sets the try's failure; the answer that
	// followed takes it back, or the Route and Usage read a 502 failNotice
	// though the agent got the whole answer
	r := s.trace.routes[len(s.trace.routes)-1]
	if r.Status != 200 || r.Error != "" || len(r.Tries) != 1 || r.Tries[0].Fail != "" || r.Tries[0].Status != 200 {
		t.Fatalf("an answer after a notice is recorded as a failure: status %d %q, tries %+v", r.Status, r.Error, r.Tries)
	}
}

// midStreamNoticeApart says the answer, waits until the agent has it, then
// says the rest one event to a write, a gap apart: a notice split across
// deltas arrives in writes of its own, as a stream read as it comes does.
type midStreamNoticeApart struct {
	first string
	rest  []string
	gap   time.Duration
	goOn  chan struct{}
}

func (u *midStreamNoticeApart) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, u.first)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	<-u.goOn
	for _, ev := range u.rest {
		io.WriteString(w, ev)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		time.Sleep(u.gap)
	}
}

// A notice's deltas each arriving in a write of their own, after the answer
// has begun, are still one notice: the held text is read once (not again on
// every write), none of it reaches the agent, and the turn ends with the
// stream's error. The same-write case above hid this path: the old code
// re-read the held event on the next write and added its text to afterRaw
// twice, so the pending notice was taken for an answer.
func TestMidAnswerSplitNoticeAcrossWritesIsCaught(t *testing.T) {
	fresh(t)
	const answer = "The answer begins here."
	parts := splitNoticeCases[0].parts // Chat's split
	up := &midStreamNoticeApart{
		first: sse(`data: ` + chatText("m", answer)),
		rest: []string{
			sse(`data: ` + chatText("m", parts[0])),
			sse(`data: ` + chatText("m", parts[1])),
			sse(`data: ` + chatStop("m")),
			sse(`data: [DONE]`),
		},
		gap:  20 * time.Millisecond,
		goOn: make(chan struct{}),
	}
	done := make(chan struct{})
	defer func() {
		select {
		case <-up.goOn:
		default:
			close(up.goOn)
		}
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}()
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamSaid("from b")}}}
	scriptedOn(t, "b", provider.Chat, b)
	refusalGroup(t, "a/m", "b/m")

	s := New()
	rec := &firstWriteRecorder{ResponseRecorder: httptest.NewRecorder(), wrote: make(chan struct{})}
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	go func() {
		s.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-rec.wrote:
	case <-time.After(5 * time.Second):
		t.Fatal("the answer before the notice never reached the agent")
	}
	close(up.goOn)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end after the split notice")
	}

	body := rec.Body.String()
	if !strings.Contains(body, answer) {
		t.Fatalf("the answer before the notice isn't there: %s", body)
	}
	if strings.Contains(body, `"content":"`+parts[0]) || strings.Contains(body, `"content":"`+parts[1]) {
		t.Fatalf("the split notice went to the agent as the answer: %s", body)
	}
	if !strings.Contains(body, `"error"`) || !strings.Contains(body, "updating") {
		t.Fatalf("the split notice didn't end the turn with an error: %s", body)
	}
	if b.n != 0 {
		t.Fatalf("the next member was asked %d times after the answer began", b.n)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) != 1 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v; want one failNotice, no rest", r.Tries)
	}
}

// A notice that arrives after the answer has begun ends the turn in every
// protocol, not only Chat: what came before the notice goes to the agent,
// the notice itself never does, and the next member isn't asked after the
// answer began.
func TestNoticeAfterAnAnswerEndsTheTurnInEveryProtocol(t *testing.T) {
	const answer = "The answer begins here."
	for _, c := range []struct {
		name   string
		proto  provider.Protocol
		path   string
		ask    string
		first  string
		rest   string
		needle string
	}{
		{"chat", provider.Chat, "/v1/chat/completions",
			`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
			sse(`data: ` + chatText("m", answer)),
			sse(`data: `+chatText("m", vendorNotice), `data: `+chatStop("m"), `data: [DONE]`),
			`"content":"` + vendorNotice + `"`},
		{"anthropic", provider.Anthropic, "/v1/messages",
			`{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`,
			sse(
				`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m1","role":"assistant","model":"m","content":[],"usage":{"input_tokens":3}}}`,
				`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				splitDelta(provider.Anthropic, answer)),
			sse(
				splitDelta(provider.Anthropic, vendorNotice),
				`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
				`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
				`event: message_stop`+"\n"+`data: {"type":"message_stop"}`),
			`"text":"` + vendorNotice + `"`},
		{"responses", provider.Responses, "/v1/responses", codexAsk,
			sse(
				`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}`,
				splitDelta(provider.Responses, answer)),
			sse(
				splitDelta(provider.Responses, vendorNotice),
				`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r1","status":"completed","usage":{"input_tokens":3,"output_tokens":4}}}`),
			`"delta":"` + vendorNotice + `"`},
		{"gemini", provider.Gemini, "/v1beta/models/group/g:streamGenerateContent?alt=sse",
			`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`,
			sse(splitDelta(provider.Gemini, answer)),
			sse(splitDelta(provider.Gemini, vendorNotice),
				`data: {"candidates":[{"content":{"role":"model","parts":[]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":4}}`),
			`"text":"` + vendorNotice + `"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			up := &midStreamNotice{first: c.first, rest: c.rest, goOn: make(chan struct{})}
			done := make(chan struct{})
			// A failed assertion below must not leave the handler waiting on
			// goOn while srv.Close waits for it, nor the gateway's goroutine
			// writing after the test: open the gate, then wait for it to end.
			defer func() {
				select {
				case <-up.goOn:
				default:
					close(up.goOn)
				}
				select {
				case <-done:
				case <-time.After(time.Second):
				}
			}()
			srv := httptest.NewServer(up)
			t.Cleanup(srv.Close)
			p := provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}}
			switch c.proto {
			case provider.Anthropic:
				p.Anthropic = srv.URL
			case provider.Responses:
				p.Responses = srv.URL + "/v1"
			case provider.Gemini:
				p.Gemini = srv.URL + "/v1beta"
			default:
				p.Chat = srv.URL + "/v1"
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			b := &scripted{replies: []reply{{200, "text/event-stream", noticeAnswerStream(c.proto, "from b")}}}
			scriptedOn(t, "b", c.proto, b)
			refusalGroup(t, "a/m", "b/m")

			s := New()
			rec := &firstWriteRecorder{ResponseRecorder: httptest.NewRecorder(), wrote: make(chan struct{})}
			req := httptest.NewRequest("POST", c.path, strings.NewReader(c.ask))
			go func() {
				s.Handler().ServeHTTP(rec, req)
				close(done)
			}()
			select {
			case <-rec.wrote:
			case <-time.After(5 * time.Second):
				t.Fatal("the answer before the notice never reached the agent")
			}
			close(up.goOn)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("the turn did not end after the notice")
			}

			body := rec.Body.String()
			if !strings.Contains(body, answer) {
				t.Fatalf("the answer before the notice isn't there: %s", body)
			}
			if strings.Contains(body, c.needle) {
				t.Fatalf("the notice was handed on as the answer: %s", body)
			}
			if !strings.Contains(body, `"error"`) || !strings.Contains(body, "updating") {
				t.Fatalf("the notice didn't end the turn with an error: %s", body)
			}
			if b.n != 0 {
				t.Fatalf("the next member was asked %d times after the answer began", b.n)
			}
			r := s.trace.routes[len(s.trace.routes)-1]
			if len(r.Tries) != 1 || r.Tries[0].Fail != failNotice || r.Tries[0].Rest != nil {
				t.Fatalf("tries: %+v; want one failNotice, no rest", r.Tries)
			}
		})
	}
}
