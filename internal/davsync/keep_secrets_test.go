package davsync

import (
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
)

// #1821: an upload with keys from a magpie that knows no access key (one
// before v0.1.1142, or one it was never given on) has the provider's key
// and no AccessKey ID or Secret. The server's are kept while the key is
// the same, so the next computer to sync doesn't lose them; a keyless
// upload keeps the server's secret headers as it keeps its keys.
func TestTakeKeepsAccessKey(t *testing.T) {
	server := provider.Provider{ID: "volcengine", Name: "Old", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3",
		Key: "ark-k", AccessKeyID: "AK-server", SecretAccessKey: "SK-server",
		Headers: map[string]string{"X-Api-Token": "hdr-server"}}
	for _, c := range []struct {
		name           string
		keys           bool
		incoming       provider.Provider
		wantAK, wantHd string
	}{
		{"same key, no access key", true, provider.Provider{Key: "ark-k"}, "AK-server", ""},
		{"another key", true, provider.Provider{Key: "ark-other"}, "", ""},
		{"keyless upload", false, provider.Provider{}, "AK-server", "hdr-server"},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.incoming
			in.ID, in.Name, in.Chat = "volcengine", "New", server.Chat
			to := backup.Bundle{Keys: true, Providers: []provider.Provider{server}}
			take(&to, backup.Bundle{Keys: c.keys, Providers: []provider.Provider{in}}, "providers")
			got := to.Providers[0]
			if got.AccessKeyID != c.wantAK || (c.wantAK != "") != (got.SecretAccessKey == "SK-server") || got.Name != "New" {
				t.Errorf("merged %+v, want access key %q", got, c.wantAK)
			}
			if got.Headers["X-Api-Token"] != c.wantHd {
				t.Errorf("headers %v, want %q", got.Headers, c.wantHd)
			}
		})
	}
}

// A sync upload that names another scheme or host than the server's is
// another address: the server's key, balance token and access key are not
// sent there, nor is a key the upload carried from the server. One given
// by the upload for the new host stays. A path change on the same host is
// the same account, and keeps the server's.
func TestTakeDoesNotCarrySecretsToANewHost(t *testing.T) {
	server := provider.Provider{ID: "relay", Name: "Old", Chat: "https://old.example.com/v1",
		Key: "sk-server", BalanceToken: "balance-server", AccessKeyID: "AK-server", SecretAccessKey: "SK-server",
		Headers: map[string]string{"X-Api-Key": "header-server", "X-Team": "plain"}}
	for _, c := range []struct {
		name     string
		keys     bool
		incoming provider.Provider
		wantKey  string
		wantTok  string
		wantAK   string
		wantSK   string
		wantHdr  string
	}{
		{"keyless upload", false, provider.Provider{},
			"", "", "", "", ""},
		{"server's key carried", true, provider.Provider{Key: "sk-server", BalanceToken: "balance-server", AccessKeyID: "AK-server", SecretAccessKey: "SK-server", Headers: map[string]string{"X-Api-Key": "header-server"}},
			"", "", "", "", ""},
		{"a new key", true, provider.Provider{Key: "sk-new", AccessKeyID: "AK-new", SecretAccessKey: "SK-new"},
			"sk-new", "", "AK-new", "SK-new", ""},
		{"path on the same host", false, provider.Provider{Chat: "https://old.example.com/v2"},
			"sk-server", "balance-server", "AK-server", "SK-server", "header-server"},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.incoming
			in.ID, in.Name = "relay", "New"
			if in.Chat == "" {
				in.Chat = "https://new.example.com/v1"
			}
			to := backup.Bundle{Keys: true, Providers: []provider.Provider{server}}
			from := backup.Bundle{Keys: c.keys, Providers: []provider.Provider{in}}
			take(&to, from, "providers")
			if len(to.Providers) != 1 {
				t.Fatalf("providers: %+v", to.Providers)
			}
			got := to.Providers[0]
			if got.Key != c.wantKey || got.BalanceToken != c.wantTok || got.AccessKeyID != c.wantAK ||
				got.SecretAccessKey != c.wantSK || got.Headers["X-Api-Key"] != c.wantHdr {
				t.Fatalf("merged %+v, want key %q token %q access %q %q header %q",
					got, c.wantKey, c.wantTok, c.wantAK, c.wantSK, c.wantHdr)
			}
			if got.Chat != in.Chat || got.Name != in.Name {
				t.Fatalf("merged %+v, want the incoming name and address", got)
			}
		})
	}
}
