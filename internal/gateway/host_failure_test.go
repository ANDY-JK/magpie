package gateway

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// hostQuitVendor answers every request with the local plugin host's own
// failure, as the plugin's fetch would when the host quit or is restarting.
type hostQuitVendor struct {
	mu sync.Mutex
	n  int
}

func (v *hostQuitVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	v.mu.Lock()
	v.n++
	v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	io.WriteString(w, `{"error":{"type":"server_error","message":"the plugin host quit: exit status 1"}}`)
}

func (v *hostQuitVendor) hits() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.n
}

// The local plugin host's own errors are their own kind of failure: none of
// the vendor's and none of the account's (scenario-5).
func TestFailureSaysThePluginHostQuit(t *testing.T) {
	for _, body := range []string{
		`{"error":{"type":"server_error","message":"the plugin host quit: exit status 1"}}`,
		`the plugin host is gone`,
		`Post "http://127.0.0.1/v1": writing to the plugin host: broken pipe`,
		hostRestarting,
	} {
		if got := failure(http.StatusBadGateway, []byte(body)); got != failHost {
			t.Errorf("failure(%q) = %s, want %s", body, got, failHost)
		}
	}
	// a vendor's 502 is still the vendor's
	if got := failure(http.StatusBadGateway, []byte("bad gateway")); got == failHost {
		t.Errorf("a vendor's 502 read as the plugin host: %s", got)
	}
	// what the agent is told keeps the host's own words after it, so the
	// failure still reads as the host's
	wrapped := hostErr(fmt.Errorf("the plugin host quit: exit status 1"))
	if !strings.Contains(wrapped.Error(), hostRestarting) || failure(http.StatusBadGateway, []byte(wrapped.Error())) != failHost {
		t.Errorf("the host's error told as %q, not the restarting message", wrapped)
	}
}

// silentHostError words a host failure without any of hostQuitWords: only
// the sentinel says what it is.
type silentHostError struct{ err error }

func (e silentHostError) Error() string { return "the worker stopped" }
func (e silentHostError) Unwrap() error { return e.err }

// The host's sentinel tells a host failure before its words do, and the
// sentinel survives hostErr's wrapper; the older words still say it too, for
// an error from elsewhere (a remote magpie, an older host).
func TestHostFailureToldByItsSentinel(t *testing.T) {
	for _, sentinel := range []error{plugin.ErrHostQuit, plugin.ErrHostGone} {
		wrapped := hostErr(silentHostError{err: sentinel})
		if !errors.Is(wrapped, sentinel) {
			t.Errorf("hostErr lost %v: %q", sentinel, wrapped)
		}
		if got := failure(http.StatusBadGateway, []byte(wrapped.Error())); got != failHost {
			t.Errorf("a host failure worded otherwise read as %s: %q", got, wrapped)
		}
	}
	if got := failure(http.StatusBadGateway, []byte("the plugin host is gone")); got != failHost {
		t.Errorf("the host's older words read as %s", got)
	}
	// the sentinel alone tells it, with no host words in the body: a stream
	// that ended on the error keeps the error for failure() to read it
	for _, sentinel := range []error{plugin.ErrHostQuit, plugin.ErrHostGone} {
		if got := failure(http.StatusBadGateway, []byte("the worker stopped"), silentHostError{err: sentinel}); got != failHost {
			t.Errorf("a host failure worded otherwise with %v read as %s", sentinel, got)
		}
	}
}

// The plugin host's own failure is no moment a pause mends: neither the
// same-one retries (passingWhy) nor the group's patience (busyWhy) ask it
// again, by its sentinel or its older words — the words stay the fallback
// for an error from elsewhere.
func TestAHostFailureIsNoPassingOne(t *testing.T) {
	for _, c := range []struct {
		name string
		body string
		err  error
	}{
		{"the sentinel alone", "the worker stopped", silentHostError{err: plugin.ErrHostQuit}},
		{"the host's older words", "the plugin host quit: exit status 1", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if wait, ok := passingWhy(http.StatusBadGateway, nil, []byte(c.body), 0, "", c.err); ok {
				t.Fatalf("passingWhy(%q) = %v, want no retry of the same one", c.body, wait)
			}
			if busyWhy(http.StatusBadGateway, []byte(c.body), "", c.err) {
				t.Fatalf("busyWhy(%q) = true, want no patience for the dead host", c.body)
			}
		})
	}
}

// hostStream is a reply that says one chunk and then ends as the local plugin
// host did, worded as silentHostError: only the sentinel says what it is.
type hostStream struct {
	sent  bool
	after error
}

func (s *hostStream) Read(p []byte) (int, error) {
	if !s.sent {
		s.sent = true
		return copy(p, `data: {"choices":[{"delta":{"content":"partial"}}]}`+"\n\n"), nil
	}
	return 0, s.after
}

func (s *hostStream) Close() error { return nil }

// A stream the local plugin host ended mid-reply is the host's failure, not
// the account's, even when the host words it otherwise: the error the read
// ended on says so by its sentinel, and failureOf reads it before the words.
func TestStreamReadFailureToldByItsSentinel(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "plug", Name: "Plug", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       &hostStream{after: silentHostError{err: plugin.ErrHostQuit}},
			Request:    r,
		}, nil
	})}
	code, body := postAs(t, s, "", `{"model":"plug/m1","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusOK || !strings.Contains(body, "partial") || !strings.Contains(body, "the worker stopped") {
		t.Fatalf("the stream the host ended = %d %s", code, body)
	}
	routes := s.trace.routes
	if len(routes) != 1 || len(routes[0].Tries) != 1 {
		t.Fatalf("routes = %+v", routes)
	}
	try := routes[0].Tries[0]
	if try.Fail != failHost {
		t.Fatalf("a host stream failure worded otherwise read as %s: %q", try.Fail, try.Error)
	}
	if try.Rest != nil && try.Rest.By != "off" {
		t.Fatalf("the host's stream failure rested the account: %+v", try.Rest)
	}
}

// A host failure worded otherwise is the host's through a group's failover
// and its patience too, not the account's: every try is told as the host's,
// no member rests, the models' health is untouched, and neither the
// same-one retries nor the group's patience ask the dead host again.
func TestHostStreamFailureRestsNothingInFailoverOrPatience(t *testing.T) {
	fresh(t)
	for _, id := range []string{"a", "b"} {
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered, Patience: 1}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       &hostStream{after: silentHostError{err: plugin.ErrHostQuit}},
			Request:    r,
		}, nil
	})}
	scaled(t, 3*time.Second) // shrinks the pauses; the group's patience is its own second

	code, body := sendTo(s, "/v1/messages", `{"model":"group/g","max_tokens":10,"stream":false,"messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusBadGateway || !strings.Contains(body, "the worker stopped") {
		t.Fatalf("the host's turn = %d %s", code, body)
	}
	r := lastRoute(s)
	if len(r.Tries) != 2 {
		t.Fatalf("tries = %+v; want a and b once each, not the dead host asked again", r.Tries)
	}
	for i, try := range r.Tries {
		if try.Fail != failHost {
			t.Fatalf("try %d = %+v; a host failure worded otherwise read as %s", i, try, try.Fail)
		}
		if try.Rest != nil && try.Rest.By != "off" {
			t.Fatalf("try %d rested for the host: %+v", i, try)
		}
		if try.Again != 0 || try.Replan > 0 {
			t.Fatalf("try %d was asked again for the dead host: %+v", i, try)
		}
	}
	for _, id := range []string{"a/m", "b/m"} {
		if got := healthOf(id, time.Now()); got != 1 {
			t.Fatalf("%s's health = %v after a host failure, want 1", id, got)
		}
	}
	for _, id := range []string{"a", "b"} {
		if _, resting := restOf(id); resting {
			t.Fatalf("the host's failure rested %s", id)
		}
	}
	// the rest chain reads the sentinel too, whatever the words
	c := candidate{p: provider.Provider{ID: "a", Name: "A", Key: "k"}, model: "m", rest: "a"}
	rest := s.restAfterMarked(c, http.StatusBadGateway, nil, []byte("the worker stopped"), false, silentHostError{err: plugin.ErrHostQuit})
	if rest.Why != failHost || rest.By != "off" {
		t.Fatalf("restAfterMarked read the host's error as %+v", rest)
	}
}

// A host failure rests nothing and counts nowhere: the host restarts by
// itself, and the next request asks the same account again.
func TestHostFailureRestsNothing(t *testing.T) {
	fresh(t)
	s := New()
	c := candidate{p: provider.Provider{ID: "relay", Name: "Relay", Key: "k"}, model: "m", rest: "relay"}
	body := []byte(`{"error":{"type":"server_error","message":"the plugin host quit: exit status 1"}}`)
	before := healthOf(c.restID(), time.Now())
	rest := s.restAfterMarked(c, http.StatusBadGateway, nil, body, false)
	if rest.Why != failHost || rest.By != "off" || rest.Until.After(time.Now()) {
		t.Fatalf("the host's rest = %+v, want off and past", rest)
	}
	if got := healthOf(c.restID(), time.Now()); got != before {
		t.Fatalf("the host's failure counted against the model: health %v, was %v", got, before)
	}
	if _, resting := restingOf(c); resting {
		t.Fatal("the host's failure rested the account")
	}
}

// A request whose every failed try was the plugin host's is no outage of
// the channels: the all-down notice waits for a vendor's failure.
func TestHostFailureIsNoAllDown(t *testing.T) {
	fresh(t)
	c := candidate{p: provider.Provider{ID: "relay", Name: "Relay", Key: "k"}, model: "m", rest: "relay"}
	restEvery(t, []candidate{c})
	var said []string
	AllDownAlert = func(model string) { said = append(said, model) }
	t.Cleanup(func() { AllDownAlert = nil })

	downSaid([]candidate{c}, "m", http.StatusBadGateway, []Try{
		{Done: true, Status: http.StatusBadGateway, Fail: failHost},
		{Done: true, Status: http.StatusBadGateway, Fail: failHost},
	})
	if len(said) != 0 {
		t.Fatalf("a host-only failure said all-down: %v", said)
	}
	// one vendor failure among them is the channels' again
	downSaid([]candidate{c}, "m", http.StatusBadGateway, []Try{
		{Done: true, Status: http.StatusBadGateway, Fail: failHost},
		{Done: true, Status: http.StatusBadGateway, Fail: failOther},
	})
	if len(said) != 1 {
		t.Fatalf("the vendor's failure not said all-down: %v", said)
	}
}

// A group whose members' plugin host quit: the host is no vendor, so no
// member rests, the model's health is untouched, and the next request asks
// the host again instead of routing around it.
func TestGroupTriesAQuitHostAgain(t *testing.T) {
	fresh(t)
	a, b := &hostQuitVendor{}, &hostQuitVendor{}
	serveOn(t, "a", "ka", []string{"ma"}, a)
	serveOn(t, "b", "kb", []string{"mb"}, b)
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"a/ma", "b/mb"}, Routing: provider.Ordered, Patience: provider.PatienceOff}); err != nil {
		t.Fatal(err)
	}
	s := New()
	ask := func() (int, string) {
		return postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	}

	code, body := ask()
	if code != http.StatusBadGateway {
		t.Fatalf("the quit host's turn = %d %s", code, body)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	if len(r.Tries) < 2 {
		t.Fatalf("the tries = %+v, want both members", r.Tries)
	}
	for i, try := range r.Tries {
		if try.Fail != failHost {
			t.Fatalf("try %d = %+v, want the host's failure", i, try)
		}
	}
	if r.Tries[0].Rest != nil {
		t.Fatalf("the first member rested for the host: %+v", r.Tries[0].Rest)
	}
	if got := healthOf("a/ma", time.Now()); got != 1 {
		t.Fatalf("the host's failure counted against a/ma: health %v", got)
	}

	// the next request asks the same first member again: nothing rested it
	code, body = ask()
	if code != http.StatusBadGateway {
		t.Fatalf("the second turn = %d %s", code, body)
	}
	if a.hits() != 2 {
		t.Fatalf("after the host quit, a was asked %d times, want 2", a.hits())
	}
}
