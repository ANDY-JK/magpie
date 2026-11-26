package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A vendor that says what its window is gets believed when its number is
// lower than what magpie thought: the next request is compacted at the
// number the vendor gave, instead of bouncing off the same 400.
func TestSaidLimitTokens(t *testing.T) {
	for body, want := range map[string]int{
		`{"error":{"message":"This model's maximum context length is 8192 tokens. However, you requested 9000 tokens"}}`: 8192,
		`{"error":{"message":"maximum context length is 65536"}}`:                                                        65536,
		`{"error":{"message":"context window is 128,000 tokens"}}`:                                                       128000,
		`{"error":{"message":"prompt is too long"}}`:                                                                     0,
	} {
		if got := saidLimitTokens(body); got != want {
			t.Errorf("%s -> %d, want %d", body, got, want)
		}
	}
}

func TestNoteSaidLowersTheWindow(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://relay.test/v1",
		Models: []string{"m"}, Contexts: map[string]int{"m": 1000000}}); err != nil {
		t.Fatal(err)
	}
	p0, _ := provider.Find("relay")
	c := candidate{p: *p0, model: "m"}
	body := []byte(`{"error":{"message":"This model's maximum context length is 128000 tokens"}}`)
	noteSaidLimit(c, 400, body)
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.ContextOf("m"); got != 128000 {
		t.Fatalf("the window is %d, want 128000", got)
	}
	// a bigger number from the vendor leaves the lower one alone
	noteSaidLimit(c, 400, []byte(`{"error":{"message":"maximum context length is 200000 tokens"}}`))
	p, _ = provider.Find("relay")
	if got := p.ContextOf("m"); got != 128000 {
		t.Fatalf("a bigger claim changed the window to %d", got)
	}
}
