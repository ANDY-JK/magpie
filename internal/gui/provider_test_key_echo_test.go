package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// A test's answer reaches the page without a key a vendor echoed in it:
// a refusal that names the key it refused, and a model's own words in a
// self-report, are scrubbed where the page reads them.
func TestProviderTestAnswerKeepsTheKeyOut(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	key := "sk-live-1234567890abcdef"
	key401 := "sk-live-401feed0987654321"
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = rw.Write([]byte(`{"data":[{"id":"gpt-6-sol"}]}`))
			return
		}
		var in struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Model == "gpt-6-401" {
			rw.WriteHeader(http.StatusUnauthorized)
			_, _ = rw.Write([]byte(`{"error":{"message":"Incorrect API key provided: ` + key401 + `"}}`))
			return
		}
		content := "hi"
		if len(in.Messages) > 0 && strings.Contains(in.Messages[0].Content, "name of the model") {
			content = "I am " + key
		}
		_, _ = rw.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"` + content + `"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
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
	post("/api/provider/save", `{"id":"relay","name":"Relay","key":"`+key+`","chat":"`+srv.URL+`/v1","models":["gpt-6-sol"],"new":true}`)
	w := post("/api/provider/test", `{"id":"relay","test":["gpt-6-sol"],"identity":true}`)
	if strings.Contains(w.Body.String(), key) {
		t.Fatalf("the test answer says the key: %s", w.Body)
	}
	// the endpoint's own test, refused 401 with the key echoed
	post("/api/provider/save", `{"id":"relay401","name":"Relay 401","key":"`+key401+`","chat":"`+srv.URL+`/v1","models":["gpt-6-401"],"new":true}`)
	w = post("/api/provider/test", `{"id":"relay401"}`)
	if !strings.Contains(w.Body.String(), `"status":401`) {
		t.Fatalf("the refusal is not the test's answer: %s", w.Body)
	}
	if strings.Contains(w.Body.String(), key401) {
		t.Fatalf("the refusal says the key: %s", w.Body)
	}
}
