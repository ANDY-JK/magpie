package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A provider saved at another host drops the key it had: the save's answer
// says keyCleared and the key is gone. A path change alone is the same
// host, and keeps it.
func TestProviderSaveClearsKeyWhenHostMoves(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	// both are loopback, so a save with no key is one the provider may keep
	newServer := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			_, _ = rw.Write([]byte(`{"data":[]}`))
		}))
	}
	a, b := newServer(), newServer()
	defer a.Close()
	defer b.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/provider/save", strings.NewReader(body)))
		return w
	}
	save := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		w := post(body)
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return w
	}
	const key = "relay-key-0123456789abcdef"
	save(`{"id":"relay","name":"Relay","key":"` + key + `","chat":"` + a.URL + `/v1","models":["m"],"new":true}`)
	// a path change alone keeps the key
	w := save(`{"id":"relay","key":"","chat":"` + a.URL + `/v1/other","models":["m"]}`)
	var state struct {
		KeyCleared bool `json:"keyCleared"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &state)
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if state.KeyCleared || p.Key != key || p.Chat != a.URL+"/v1/other" {
		t.Fatalf("a path change dropped the key: %+v, answer %s", p, w.Body)
	}
	// a host that needs a key: the save is refused rather than keep the old
	// key for it, and what was saved stays as it was
	if w := post(`{"id":"relay","key":"","chat":"https://relay.example/v1","models":["m"]}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a moved save with no key for a public host was taken: %d %s", w.Code, w.Body)
	}
	p, err = provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != key || p.Chat != a.URL+"/v1/other" {
		t.Fatalf("a refused move changed what was saved: %+v", p)
	}
	// another loopback host is another place: the key goes, and the answer
	// says so
	w = save(`{"id":"relay","key":"","chat":"` + b.URL + `/v1","models":["m"]}`)
	state.KeyCleared = false
	_ = json.Unmarshal(w.Body.Bytes(), &state)
	p, err = provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if !state.KeyCleared {
		t.Fatalf("the answer doesn't say the key was cleared: %s", w.Body)
	}
	if p.Key != "" || p.Chat != b.URL+"/v1" {
		t.Fatalf("the moved provider kept the key: %+v", p)
	}
	// a list pasted at the new host keeps only its new key
	const newKey = "relay-key-new-9876543210"
	save(`{"id":"relay2","name":"Relay 2","key":"` + key + `","chat":"` + a.URL + `/v1","models":["m"],"new":true}`)
	save(`{"id":"relay2","key":"` + key + `,` + newKey + `","chat":"` + b.URL + `/v1","models":["m"]}`)
	p, err = provider.Find("relay2")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != newKey || p.HasKey(key) {
		t.Fatalf("a pasted old key followed to a new host: %+v", p)
	}
}

// A test of an address typed in the editor, before any Save, doesn't send
// the saved key to the new host: the probe asks it with no key.
func TestProviderTypedTestKeepsTheSavedKeyOffANewHost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	a := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_, _ = rw.Write([]byte(`{"data":[]}`))
	}))
	defer a.Close()
	var mu sync.Mutex
	var auth []string
	b := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		_, _ = rw.Write([]byte(`{"data":[]}`))
	}))
	defer b.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	const key = "relay-key-0123456789abcdef"
	post("/api/provider/save", `{"id":"relay","name":"Relay","key":"`+key+`","chat":"`+a.URL+`/v1","models":["m"],"new":true}`)
	post("/api/provider/test", `{"id":"relay","typed":true,"chat":"`+b.URL+`/v1","models":["m"],"test":["m"]}`)
	mu.Lock()
	defer mu.Unlock()
	for _, h := range auth {
		if strings.Contains(h, key) {
			t.Fatalf("a test of the typed address sent the saved key there: %q", h)
		}
	}
}

// The editor's balance check of an address typed elsewhere asks the saved
// address's token of no one: a blank token with a moved URL is not sent.
func TestBalanceCheckKeepsTokenOffANewHost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	a := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_, _ = rw.Write([]byte(`{"data":[]}`))
	}))
	defer a.Close()
	var mu sync.Mutex
	var auth []string
	b := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		_, _ = rw.Write([]byte(`{"balance":0}`))
	}))
	defer b.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	const key, token = "relay-key-0123456789abcdef", "bt-0123456789abcdef"
	post("/api/provider/save", `{"id":"relay","name":"Relay","key":"`+key+`","chat":"`+a.URL+`/v1","balanceURL":"`+a.URL+`/balance","balanceToken":"`+token+`","models":["m"],"new":true}`)
	post("/api/provider/balance", `{"id":"relay","balanceURL":"`+b.URL+`/balance"}`)
	mu.Lock()
	defer mu.Unlock()
	// with no credential made for the typed host, Balance asks it nothing
	// (the key and the token are cleared); if it does ask, the saved one
	// isn't there
	for _, h := range auth {
		if strings.Contains(h, token) {
			t.Fatalf("the saved balance token went to the typed host: %q", h)
		}
	}
}

// A key pasted with spaces around it is the same key Save would store: a
// move to another host sees it as the saved one, and clears it.
func TestProviderSaveTrimsPastedKeyBeforeComparing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	srvOf := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			_, _ = rw.Write([]byte(`{"data":[]}`))
		}))
	}
	a, b := srvOf(), srvOf()
	defer a.Close()
	defer b.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	save := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/provider/save", strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return w
	}
	const key = "relay-key-0123456789abcdef"
	save(`{"id":"relay","name":"Relay","key":"` + key + `","chat":"` + a.URL + `/v1","models":["m"],"new":true}`)
	save(`{"id":"relay","key":" ` + key + ` ","chat":"` + b.URL + `/v1","models":["m"]}`)
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != "" {
		t.Fatalf("a padded old key followed to a new host: %+v", p)
	}
}

// A provider's address typed without a scheme is saved as https: the form's
// "relay.example" and the saved "https://relay.example" are the same host,
// and a move to another one clears the key.
func TestProviderSaveSchemeLessHostMoves(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	srvOf := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			_, _ = rw.Write([]byte(`{"data":[]}`))
		}))
	}
	a, b := srvOf(), srvOf()
	defer a.Close()
	defer b.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	save := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/provider/save", strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return w
	}
	const key = "relay-key-0123456789abcdef"
	save(`{"id":"relay","name":"Relay","key":"` + key + `","chat":"` + a.URL + `/v1","models":["m"],"new":true}`)
	noScheme := strings.TrimPrefix(b.URL, "http://")
	w := save(`{"id":"relay","key":"","chat":"` + noScheme + `/v1","models":["m"]}`)
	var state struct {
		KeyCleared bool `json:"keyCleared"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &state)
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if !state.KeyCleared || p.Key != "" || p.Chat != "https://"+noScheme+"/v1" {
		t.Fatalf("a scheme-less new host kept the key: %+v, answer %s", p, w.Body)
	}
}

// A balance token is a credential for its own address: a new Balance URL
// clears it as it clears the key, unless the form gives a new one.
func TestProviderSaveClearsBalanceTokenWhenHostMoves(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	srvOf := func() *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			_, _ = rw.Write([]byte(`{"data":[]}`))
		}))
	}
	a, b := srvOf(), srvOf()
	defer a.Close()
	defer b.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	save := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/provider/save", strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return w
	}
	const key, token = "relay-key-0123456789abcdef", "bt-0123456789abcdef"
	save(`{"id":"relay","name":"Relay","key":"` + key + `","chat":"` + a.URL + `/v1","balanceURL":"` + a.URL + `/balance","balanceToken":"` + token + `","models":["m"],"new":true}`)
	if p, _ := provider.Find("relay"); p == nil || p.BalanceToken != token {
		t.Fatalf("the token wasn't saved: %+v", p)
	}
	save(`{"id":"relay","key":"","chat":"` + a.URL + `/v1","balanceURL":"` + b.URL + `/balance","models":["m"]}`)
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.BalanceToken != "" || p.Key != "" {
		t.Fatalf("the moved balance address kept a credential: %+v", p)
	}
}

// A preset's own region/plan choice moves the provider between the vendor's
// addresses: the key stays, the user typed no other host.
func TestProviderSaveKeepsKeyAcrossPresetRegion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	pr := provider.Preset("qwencloud")
	if pr == nil || len(pr.Regions) < 2 {
		t.Fatal("qwencloud's regions are gone")
	}
	region := pr.Regions[1]
	const key = "relay-key-0123456789abcdef"
	if err := provider.Save(provider.Provider{ID: "qwen", Name: "Qwen Cloud", Preset: "qwencloud", Key: key,
		Chat: pr.Chat, Anthropic: pr.Anthropic, Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/provider/save", strings.NewReader(
		`{"id":"qwen","preset":"qwencloud","key":"","chat":"`+region.Chat+`","anthropic":"`+region.Anthropic+`","models":["m"]}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	p, err := provider.Find("qwen")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != key || p.Chat != region.Chat || p.Anthropic != region.Anthropic {
		t.Fatalf("a preset's own region dropped the key: %+v", p)
	}
	// the exemption is only from the preset's own endpoints: a provider
	// put on a relay while keeping its preset's name still moves
	pr = provider.Preset("qwencloud")
	relay := provider.Provider{Preset: "qwencloud", Chat: "https://relay.example/v1", Anthropic: "https://relay.example"}
	moved := relay
	moved.Chat, moved.Anthropic = region.Chat, region.Anthropic
	if !keyHostMoved(relay, moved) {
		t.Fatal("a region switch hid a relay's key moving to the vendor")
	}
}

// Before a Save, a test of an address typed elsewhere must not take the
// saved key or a secret header (X-Api-Key) there. The form may send the
// saved headers back, and a header typed for the new host stays. A path
// change alone keeps them.
func TestProviderTypedTestKeepsSecretHeadersOffANewHost(t *testing.T) {
	const key, hdr = "relay-key-0123456789abcdef", "header-secret-0123456789"
	saved := provider.Provider{ID: "relay", Name: "Relay", Chat: "https://old.example.com/v1", Key: key,
		BalanceToken: "balance-0123456789", Headers: map[string]string{"X-Api-Key": hdr, "X-Team": "plain"}}
	in := provider.Provider{Chat: "https://new.example.com/v1"}
	got := typed(saved, in, nil, nil)
	if got.Key != "" || got.Keys != nil || got.BalanceToken != "" || got.Headers["X-Api-Key"] != "" || got.Headers["X-Team"] != "plain" {
		t.Fatalf("the saved secrets went to the typed host: %+v", got)
	}
	// the form sends the saved headers back
	in.Headers = map[string]string{"X-Api-Key": hdr, "X-Team": "plain"}
	got = typed(saved, in, nil, nil)
	if got.Headers["X-Api-Key"] != "" || got.Headers["X-Team"] != "plain" {
		t.Fatalf("the saved header sent back went to the typed host: %+v", got.Headers)
	}
	// a header typed for the new host stays
	in.Headers = map[string]string{"X-Api-Key": "new-header-secret", "X-Team": "plain"}
	got = typed(saved, in, nil, nil)
	if got.Headers["X-Api-Key"] != "new-header-secret" || got.Headers["X-Team"] != "plain" {
		t.Fatalf("the typed header was dropped: %+v", got.Headers)
	}
	// a path on the saved host is the same address
	got = typed(saved, provider.Provider{Chat: "https://old.example.com/v2"}, nil, nil)
	if got.Key != key || got.BalanceToken != "balance-0123456789" || got.Headers["X-Api-Key"] != hdr {
		t.Fatalf("a path change dropped the saved secrets: %+v", got)
	}
	// and Bailian's workspace is a label of its preset's own host
	pr := provider.Preset("bailian-decision")
	if pr == nil || len(pr.Regions) < 2 {
		t.Fatal("bailian-decision's regions are gone")
	}
	ws := func(raw, id string) string { return strings.ReplaceAll(raw, provider.WorkspaceID, id) }
	old := provider.Provider{Preset: "bailian-decision", Decide: ws(pr.Regions[0].Decide, "ws-one")}
	next := old
	next.Decide = ws(pr.Regions[1].Decide, "ws-two")
	if keyHostMoved(old, next) {
		t.Fatal("a workspace move within the preset looked like another host")
	}
	relay := old
	relay.Decide = "https://relay.example/v1"
	if !keyHostMoved(old, relay) {
		t.Fatal("a relay hidden behind the preset's name was not another host")
	}
}

// The editor's balance check of another host doesn't send the saved API
// key, which Balance uses where it has no token, nor the saved headers
// that carry it.
func TestBalanceCheckKeepsKeyOffANewHost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	a := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_, _ = rw.Write([]byte(`{"data":[]}`))
	}))
	defer a.Close()
	var mu sync.Mutex
	var sent []string
	b := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.Header.Get("Authorization"), r.Header.Get("X-Api-Key"))
		mu.Unlock()
		_, _ = rw.Write([]byte(`{"balance":0}`))
	}))
	defer b.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	const key, hdr = "relay-key-0123456789abcdef", "header-secret-0123456789"
	post("/api/provider/save", `{"id":"relay","name":"Relay","key":"`+key+`","chat":"`+a.URL+`/v1","headers":{"X-Api-Key":"`+hdr+`","X-Team":"plain"},"models":["m"],"new":true}`)
	post("/api/provider/balance", `{"id":"relay","balanceURL":"`+b.URL+`/balance"}`)
	mu.Lock()
	defer mu.Unlock()
	for _, v := range sent {
		if strings.Contains(v, key) || strings.Contains(v, hdr) {
			t.Fatalf("the saved credential went to the typed balance host: %q", v)
		}
	}
}
