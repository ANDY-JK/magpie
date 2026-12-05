package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestIdentityChat: a model asked what it is answers in its own words, and
// Result.Identity carries them; the question is its own request, after the
// tiny test that settles whether the endpoint answers at all.
func TestIdentityChat(t *testing.T) {
	oneHome(t)
	v := newCapVendor(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any, raw string) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(raw, "name of the model you are") {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"I am GPT-X from Relay"}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	})
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestIdentity(context.Background(), []string{"gpt-x"})
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("results %+v", rs)
	}
	if rs[0].Identity != "I am GPT-X from Relay" {
		t.Fatalf("identity %q, want the model's words", rs[0].Identity)
	}
	if n := v.count(); n != 2 {
		t.Fatalf("asked %d requests, want the test and the identity question", n)
	}
}

// TestCapTextShapes: each API's unstreamed answer, its words pulled out.
func TestCapTextShapes(t *testing.T) {
	cases := []struct {
		proto Protocol
		body  string
		want  string
	}{
		{Chat, `{"choices":[{"message":{"content":"OpenAI / gpt-5"}}]}`, "OpenAI / gpt-5"},
		{Responses, `{"output":[{"type":"message","content":[{"type":"output_text","text":"resp-model"}]}]}`, "resp-model"},
		{Anthropic, `{"content":[{"type":"text","text":"claude-x"}]}`, "claude-x"},
		{Gemini, `{"candidates":[{"content":{"parts":[{"text":"gemini-y"}]}}]}`, "gemini-y"},
	}
	for _, c := range cases {
		if got := capText(c.proto, []byte(c.body)); got != c.want {
			t.Errorf("%s: %q, want %q", c.proto, got, c.want)
		}
	}
}
