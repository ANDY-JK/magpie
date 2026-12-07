package probelog

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A row is written without a key the vendor echoed: an error a request
// failed with, and the message a caller hands in for a request magpie
// didn't send through an HTTP client of its own.
func TestRowsKeepTheKeyOut(t *testing.T) {
	rows := catch(t)
	key := "sk-live-1234567890abcdef"
	ctx := With(context.Background(), KindTest, "relay", "")
	Note(ctx, "https://api.example/v1/chat/completions", http.MethodPost, time.Now(), http.StatusUnauthorized,
		errors.New(`Incorrect API key provided: `+key))
	NoteResult(ctx, "/v1/messages", time.Now(), http.StatusUnauthorized, `Incorrect API key provided: `+key)
	if len(*rows) != 2 {
		t.Fatalf("%+v", *rows)
	}
	for _, r := range *rows {
		if strings.Contains(r.Error, key) {
			t.Errorf("row %s %s says the key: %q", r.Kind, r.Endpoint, r.Error)
		}
	}
}
