package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// magpie provider set <id> url=… moves a provider to another address: a
// path or query on the same host keeps its key, and another scheme or host
// drops it (provider.Save's guard) rather than send it where it was not
// made for.
func TestProviderSetUrlDropsTheOldHostsKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	const key = "relay-key-0123456789abcdef"
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1234/v1",
		Key: key, BalanceToken: "balance-0123456789"}); err != nil {
		t.Fatal(err)
	}
	// a path on the same host is the same provider's account
	if err := providerCmd([]string{"provider", "set", "relay", "url=http://127.0.0.1:1234/v2"}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != key || p.BalanceToken != "balance-0123456789" || p.Chat != "http://127.0.0.1:1234/v2" {
		t.Fatalf("a path change dropped the key: %+v", p)
	}
	// another host is another place: the key and the token made for the
	// old one are not kept for it, and the command says the key went
	out, err := stdoutOf(t, func() error {
		return providerCmd([]string{"provider", "set", "relay", "url=http://127.0.0.1:4321/v1"})
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err = provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != "" || p.BalanceToken != "" || p.Chat != "http://127.0.0.1:4321/v1" {
		t.Fatalf("a moved provider kept the old host's secrets: %+v", p)
	}
	if !strings.Contains(out, "key saved for the old address was cleared") {
		t.Fatalf("the command didn't say the key was cleared: %q", out)
	}
	// address= goes through the same guard
	if err := providerCmd([]string{"provider", "key", "relay", key}); err != nil {
		t.Fatal(err)
	}
	out, err = stdoutOf(t, func() error {
		return providerCmd([]string{"provider", "set", "relay", "address=http://127.0.0.1:5555"})
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err = provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != "" || !strings.Contains(p.Chat, ":5555/") {
		t.Fatalf("an address= move kept the key: %+v", p)
	}
	if !strings.Contains(out, "key saved for the old address was cleared") {
		t.Fatalf("address= didn't say the key was cleared: %q", out)
	}
}
