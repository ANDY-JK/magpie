package gui

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// seedMasked saves settings whose fields hold a secret each, the ones the
// settings state is to tell the page only masked (settings.ForUI).
func seedMasked(t *testing.T) {
	t.Helper()
	s := settings.Load()
	s.Proxy = "http://me:pw@proxy.example:8080"
	s.GitHubToken = "gh-token-value"
	s.LANKey = "lan-key-value"
	s.OTel = settings.OTel{Enabled: true, Endpoint: "http://collector.example:4318",
		Headers: map[string]string{"Authorization": "Bearer otel-token", "X-Trace": "on"}}
	s.RedactAllow = []string{"ops@acme.io", "build-01"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	// Save keeps the last real proxy as ProxyCustom; off again, so the
	// masked ProxyCustom is its own here
	if s := settings.Load(); s.ProxyCustom == "" {
		t.Fatal("Save kept no last custom proxy")
	} else {
		s.Proxy = "direct"
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
}

// The state and the settings state hold no secret: the proxy and the last
// custom one without their login, the OTLP headers' names alone, the
// masking allowlist masked, and no token nor key whole. The proxy's login
// is never sent back: a save that leaves it out keeps the saved one
// (keepProxyLogin), and the OTLP values the page is shown are masked ones
// (maskedOTelHeaders).
func TestSettingsStateHoldsNoSecret(t *testing.T) {
	sandboxHome(t)
	seedMasked(t)
	forgetLastState()
	t.Cleanup(forgetLastState)
	srv := Handler(nil, nil)
	get := func(path string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	for _, path := range []string{"/api/settings", "/api/state", "/api/state?last=1"} {
		if path == "/api/state?last=1" {
			get("/api/state") // the read that keeps one
		}
		b := get(path)
		for _, secret := range []string{"me:pw", "me@", "gh-token-value", "lan-key-value", "otel-token", "ops@acme.io", "build-01"} {
			if strings.Contains(b, secret) {
				t.Errorf("%s holds %q:\n%.400s", path, secret, b)
			}
		}
		if !strings.Contains(b, "proxy.example:8080") {
			t.Errorf("%s lost the proxy's address", path)
		}
		if !strings.Contains(b, settings.MaskAllow("ops@acme.io")) {
			t.Errorf("%s holds no masked allow value", path)
		}
	}
}

// Custom again in Settings shows the address with its login's username and
// a masked password, never the password: the page's save keeps the saved
// login when the password is the mask or empty.
func TestSettingsProxyRoute(t *testing.T) {
	sandboxHome(t)
	seedMasked(t)
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/api/settings/proxy", nil))
	if rec.Code != 200 {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Proxy, ProxyCustom           string
		ProxyLogin, ProxyCustomLogin bool
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Proxy != "direct" || got.ProxyLogin {
		t.Fatalf("GET /api/settings/proxy's saved proxy: %+v", got)
	}
	shown, login := proxyShown("http://me:pw@proxy.example:8080")
	if got.ProxyCustom != shown || !login || !got.ProxyCustomLogin {
		t.Fatalf("GET /api/settings/proxy's custom proxy: %+v, want %q", got, shown)
	}
	if !strings.Contains(got.ProxyCustom, "me:") {
		t.Errorf("the login's username is not shown: %q", got.ProxyCustom)
	}
	for _, secret := range []string{"me:pw", ":pw@", "pw%40"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("the proxy route holds %q: %s", secret, rec.Body)
		}
	}
}

// The OTLP headers' values are set on their own: a save of the settings is
// told none of them and keeps what is saved, and the page reads and writes
// them through their route. Neither route tells the page a value: it is
// told them masked, and sends that back unchanged for the ones it leaves.
func TestSettingsOTelHeadersOnTheirOwn(t *testing.T) {
	sandboxHome(t)
	seedMasked(t)
	srv := Handler(nil, nil)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		var rd *strings.Reader
		if body == "" {
			rd = strings.NewReader("")
		} else {
			rd = strings.NewReader(body)
		}
		srv.ServeHTTP(rec, httptest.NewRequest(method, path, rd))
		return rec
	}
	saved := func() map[string]string {
		t.Helper()
		rec := call("GET", "/api/settings/otel-headers", "")
		if rec.Code != 200 {
			t.Fatalf("GET headers: %d %s", rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "otel-token") {
			t.Fatalf("GET headers holds the token: %s", rec.Body)
		}
		var out struct {
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Headers
	}
	masked := func(k, v string) string { return maskedOTelHeader(k, v) }
	// the page's echo of the settings, the names alone: what is saved stands
	body := `{"theme":"dark","otel":{"enabled":true,"endpoint":"http://collector.example:4318","headers":{"Authorization":""}}}`
	if rec := call("POST", "/api/settings", body); rec.Code != 200 {
		t.Fatalf("POST settings: %d %s", rec.Code, rec.Body)
	}
	if got := saved()["Authorization"]; got != masked("Authorization", "Bearer otel-token") {
		t.Fatalf("a settings save wrote over a header value: %q", got)
	}
	if got := saved()["X-Trace"]; got != masked("X-Trace", "on") {
		t.Fatalf("a settings save lost a header: %q", got)
	}
	// the route sets them, for good or refused as the OTLP check says
	if rec := call("POST", "/api/settings/otel-headers", `{"headers":{"Authorization":"Bearer otel-token-2","X-Trace":"off"}}`); rec.Code != 200 {
		t.Fatalf("POST headers: %d %s", rec.Code, rec.Body)
	}
	if got := settings.Load().OTel.Headers; got["Authorization"] != "Bearer otel-token-2" || got["X-Trace"] != "off" {
		t.Fatalf("the route did not set them: %v", got)
	}
	// a save that sends back what the page was told, and an empty value,
	// keep the saved ones: neither is a value the user typed
	echo := `{"headers":{"Authorization":"` + masked("Authorization", "Bearer otel-token-2") + `","X-Trace":""}}`
	if rec := call("POST", "/api/settings/otel-headers", echo); rec.Code != 200 {
		t.Fatalf("POST echoed headers: %d %s", rec.Code, rec.Body)
	}
	if got := settings.Load().OTel.Headers; got["Authorization"] != "Bearer otel-token-2" || got["X-Trace"] != "off" {
		t.Fatalf("an echoed or empty header wrote over a value: %v", got)
	}
	if rec := call("POST", "/api/settings/otel-headers", `{"headers":{"Bad Header":"x"}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("an invalid header was kept: %d %s", rec.Code, rec.Body)
	}
}

// The masking allowlist the page edits as shown (masked) keeps the values
// it was: a masked one stands for its value, a new one is new.
func TestSettingsRedactAllowRestoresMasked(t *testing.T) {
	sandboxHome(t)
	seedMasked(t)
	srv := Handler(nil, nil)
	post := func(allow string) {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("POST", "/api/settings/redact-allow",
			strings.NewReader(`{"allow":`+allow+`}`)))
		if rec.Code != 200 {
			t.Fatalf("POST redact-allow %s: %d %s", allow, rec.Code, rec.Body)
		}
	}
	post(`["ops@…e.io","new@acme.io"]`)
	if got := settings.Load().RedactAllow; len(got) != 2 || got[0] != "ops@acme.io" || got[1] != "new@acme.io" {
		t.Fatalf("a masked value was not the value it was: %q", got)
	}
	post(`["gone@acme.io"]`)
	if got := settings.Load().RedactAllow; len(got) != 1 || got[0] != "gone@acme.io" {
		t.Fatalf("the list was not replaced: %q", got)
	}
}

// Langfuse signs in with Basic <public>:<secret>: the page is told the
// public key, which is half its own, and the secret masked, so it still
// draws the saved Langfuse config. A save of the keys as shown keeps the
// secret.
func TestOTelBasicHeaderMasksTheSecretKey(t *testing.T) {
	sandboxHome(t)
	const public, secret = "pk-lf-public", "sk-lf-secret-value"
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(public+":"+secret))
	s := settings.Load()
	s.OTel = settings.OTel{Endpoint: "https://langfuse.example/api/public/otel",
		Headers: map[string]string{"Authorization": auth}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	srv := Handler(nil, nil)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	rec := call("GET", "/api/settings/otel-headers", "")
	var out struct {
		Headers map[string]string `json:"headers"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("GET headers: %d %s", rec.Code, rec.Body)
	}
	shown := out.Headers["Authorization"]
	payload, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(shown, "Basic "))
	if err != nil || shown != maskedOTelHeader("Authorization", auth) ||
		!strings.HasPrefix(string(payload), public+":") || strings.Contains(string(payload), secret) || strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("the Langfuse header as shown: %q (body %s)", shown, rec.Body)
	}
	// a save of the shown keys keeps the secret; a new one sets it
	if rec := call("POST", "/api/settings/otel-headers", `{"headers":{"Authorization":"`+shown+`"}}`); rec.Code != 200 {
		t.Fatalf("POST echoed keys: %d %s", rec.Code, rec.Body)
	}
	if got := settings.Load().OTel.Headers["Authorization"]; got != auth {
		t.Fatalf("an echoed Basic header wrote over the secret: %q", got)
	}
	// editing the public key alone keeps the secret: the page sends the new
	// public key with the secret key as it was shown (the mask)
	if _, shownSecret, ok := basicAuth(shown); ok {
		pkOnly := basicHeader("pk-lf-other", shownSecret)
		if rec := call("POST", "/api/settings/otel-headers", `{"headers":{"Authorization":"`+pkOnly+`"}}`); rec.Code != 200 {
			t.Fatalf("POST public key only: %d %s", rec.Code, rec.Body)
		}
		if got, want := settings.Load().OTel.Headers["Authorization"], basicHeader("pk-lf-other", secret); got != want {
			t.Fatalf("a changed public key wrote the mask over the secret: %q", got)
		}
	} else {
		t.Fatalf("the shown Basic header doesn't split: %q", shown)
	}
	if rec := call("POST", "/api/settings/otel-headers", `{"headers":{"Authorization":"Basic `+base64.StdEncoding.EncodeToString([]byte(public+":new-secret"))+`"}}`); rec.Code != 200 {
		t.Fatalf("POST new keys: %d %s", rec.Code, rec.Body)
	}
	got := settings.Load().OTel.Headers["Authorization"]
	payload, err = base64.StdEncoding.DecodeString(strings.TrimPrefix(got, "Basic "))
	if err != nil || string(payload) != public+":new-secret" {
		t.Fatalf("a new Basic header: %q", got)
	}
}
