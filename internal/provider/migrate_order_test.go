package provider

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// The routing order the user arranged (savedLogin.Order) survives a move:
// the accounts the built-in had go onto the plugin with it, not back to
// name order (D4).
func TestMoveKeepsArrangedOrder(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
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
	fakeMover(t)
	movers["fakeco"].pkg = abs
	loginsMu.Lock()
	// arranged: c first (Order 1), a second (Order 2), b last (no Order).
	if err := writeLogins([]savedLogin{
		fakeLogin("a@fake", "r-a", false, true),
		fakeLogin("b@fake", "r-b", false, true),
		func() savedLogin { l := fakeLogin("c@fake", "r-c", false, true); l.Order = 1; return l }(),
		func() savedLogin { l := fakeLogin("a@fake2", "r-a2", false, true); l.Order = 2; return l }(),
	}); err != nil {
		t.Fatal(err)
	}
	loginsMu.Unlock()

	if err := Move(ctx, "fakeco"); err != nil || !Moved("fakeco") {
		t.Fatalf("Move: %v, moved %v", err, Moved("fakeco"))
	}
	orders := map[string]int{}
	for _, l := range readLogins() {
		if l.Agent == "plugin:fakeco" || l.Agent == "fakeco" {
			orders[l.User] = l.Order
		}
	}
	if n := orders["c@fake"]; n != 1 {
		t.Fatalf("c@fake's order %d, want its 1", n)
	}
	if n := orders["a@fake2"]; n != 2 {
		t.Fatalf("a@fake2's order %d, want its 2", n)
	}
	// the order is on the saved rows the plugin's accounts are listed from:
	// c before a2, then the rest (sortLogins sorts by it)
	ordered := []string{}
	for _, l := range readLogins() {
		if l.Agent != "plugin:fakeco" {
			continue
		}
		if l.Order > 0 {
			ordered = append(ordered, l.User)
		}
	}
	if len(ordered) != 2 || ordered[0] != "c@fake" || ordered[1] != "a@fake2" {
		t.Fatalf("the moved accounts' kept order: %v", ordered)
	}
}
