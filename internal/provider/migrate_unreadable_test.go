package provider

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A built-in whose accounts can't be read right now (Kiro's token file
// unreadable for a moment) is unknown, not "no accounts": it stays a move
// candidate with why, so the Providers page keeps its line and its Move,
// and MoveRetiring doesn't take the id for done (D1).
func TestUnreadableAccountsStayAMoveCandidate(t *testing.T) {
	claudeHome(t)
	fakeMover(t)
	retiring = func() []string { return []string{"fakeco"} }
	t.Cleanup(func() { retiring = MovableIDs })
	loginsMu.Lock()
	_ = writeLogins([]savedLogin{{Agent: "fakeco", User: "a@fake", On: true, First: true, Auth: []byte(`{"token":"r-a"}`)}})
	loginsMu.Unlock()
	if c := MoveCandidates(); len(c) != 1 || c[0].ID != "fakeco" || c[0].Accounts != 1 {
		t.Fatalf("the readable account: %+v", c)
	}

	// the read fails: still a candidate, with the read's error said
	movers["fakeco"].out = func() ([]Moving, error) { return nil, errors.New("FakeCo: a@fake's sign-in can't be read") }
	c := MoveCandidates()
	if len(c) != 1 || c[0].ID != "fakeco" {
		t.Fatalf("an unreadable account left the candidate list: %+v", c)
	}
	if c[0].Error == "" {
		t.Fatalf("the read's error is not said: %+v", c[0])
	}
	if c[0].Accounts != 0 {
		t.Fatalf("accounts counted from a failed read: %+v", c[0])
	}

	// the same for MoveRetiring: the read failure is returned (a retry
	// follows at the next run), the id not taken for having no accounts
	// and no move
	retiredBuiltins["fakeco"] = true
	t.Cleanup(func() { delete(retiredBuiltins, "fakeco") })
	errs := MoveRetiring(context.Background())
	if errs["fakeco"] == nil {
		t.Fatalf("a read failure moved nothing and said nothing: %v", errs)
	}
	if Moved("fakeco") {
		t.Fatal("a read failure moved the built-in")
	}

	// the read back: the move goes as before, the real plugin installed
	// as a move does (the test plugin from ../plugin/testdata, no network)
	bun := testenv.Bun(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	movers["fakeco"].pkg = abs
	movers["fakeco"].out = func() ([]Moving, error) {
		return []Moving{{User: "a@fake", First: true, On: true, Auth: map[string]any{"type": "oauth", "refresh": "r-a", "access": "a", "expires": 9e15, "accountId": "a@fake"}}}, nil
	}
	if c := MoveCandidates(); len(c) != 1 || c[0].ID != "fakeco" || c[0].Accounts != 1 {
		t.Fatalf("the read back: %+v", c)
	}
	if errs := MoveRetiring(ctx); errs["fakeco"] != nil || !Moved("fakeco") {
		t.Fatalf("the read back, the move: %v, moved %v", errs, Moved("fakeco"))
	}
}
