package provider

import (
	"slices"
	"strings"
	"testing"
)

// A key made for one address is not sent to another, whichever way it gets
// there. Save keeps it while only a path or a query changes, and drops it
// when the scheme or host does; a key given for the new address in the same
// save stays. The other places it is carried — the other keys, the balance
// token and a Volcengine access key — go with it.
// saveMoved is the CLI's path: an address moved to another host clears the
// secrets the old one had, then Save stores what is left (Save itself stores
// what it is given; the window clears and says so itself).
func saveMoved(p Provider) error {
	if old, err := Find(p.ID); err == nil {
		p = ClearMovedSecrets(p, *old)
	}
	return Save(p)
}

func TestSaveDropsSecretsMadeForTheOldHost(t *testing.T) {
	keepSecretsHome(t)
	const key, spare, newKey = "sk-main-0123456789", "sk-spare-0123456789", "sk-new-0123456789"
	if err := saveMoved(Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1234/v1", Key: key,
		KeyName: key[:6], KeyProtocol: Chat, KeyWeight: 2, Keys: []KeyAccount{{Name: "spare", Key: spare}},
		BalanceToken: "balance-0123456789", AccessKeyID: "AK-old", SecretAccessKey: "SK-old-0123456789",
		Headers: map[string]string{"X-Api-Key": "header-secret-0123456789", "X-Team": "plain"},
		Models:  []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	secretsKept := func(t *testing.T) {
		t.Helper()
		p, err := Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		if p.Key != key || p.KeyName == "" || p.KeyProtocol != Chat || p.KeyWeight != 2 ||
			len(p.Keys) != 1 || p.Keys[0].Key != spare || p.BalanceToken != "balance-0123456789" ||
			p.AccessKeyID != "AK-old" || p.SecretAccessKey != "SK-old-0123456789" ||
			p.Headers["X-Api-Key"] != "header-secret-0123456789" || p.Headers["X-Team"] != "plain" {
			t.Fatalf("secrets of the saved host are gone: %+v", p)
		}
	}
	// a path or query change alone is the same host, and keeps them
	p, err := Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	p.Chat = "http://127.0.0.1:1234/v2?x=1"
	if err := saveMoved(*p); err != nil {
		t.Fatal(err)
	}
	secretsKept(t)

	// another host drops them all, unless the save gives its own
	p, err = Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	p.Chat = "http://127.0.0.1:4321/v1"
	if err := saveMoved(*p); err != nil {
		t.Fatal(err)
	}
	p, err = Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != "" || len(p.Keys) != 0 || p.BalanceToken != "" || p.SecretAccessKey != "" || p.AccessKeyID != "" {
		t.Fatalf("a moved save carried the old host's secrets: %+v", p)
	}
	if p.Headers["X-Api-Key"] != "" || p.Headers["X-Team"] != "plain" {
		t.Fatalf("a moved save carried the old host's secret header: %+v", p.Headers)
	}
	if p.KeyName != "" || p.KeyProtocol != "" || p.KeyWeight != 0 {
		t.Fatalf("a moved save kept the old key's name or protocol: %+v", p)
	}
	// give that host the same secrets again, then move once more in a save
	// that also gives a key for the new host: the new key stays, the spare,
	// token and access key carried from the old address still don't go
	p.Chat = "https://127.0.0.1:4321/v1"
	p.Key, p.KeyName, p.KeyProtocol, p.KeyWeight = key, key[:6], Chat, 2
	p.Keys = []KeyAccount{{Name: "spare", Key: spare}}
	p.BalanceToken, p.AccessKeyID, p.SecretAccessKey = "balance-0123456789", "AK-old", "SK-old-0123456789"
	p.Headers = map[string]string{"X-Api-Key": "header-secret-0123456789", "X-Team": "plain"}
	if err := saveMoved(*p); err != nil {
		t.Fatal(err)
	}
	p, err = Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	p.Chat = "http://127.0.0.1:4321/v1"
	p.Key, p.KeyName, p.KeyProtocol, p.KeyWeight = newKey, "new", Chat, 1
	// a header typed for the new address stays; the saved one doesn't
	p.Headers = map[string]string{"X-Api-Key": "header-secret-0123456789", "X-New-Key": "new-header-secret-0123456789", "X-Team": "plain"}
	if err := saveMoved(*p); err != nil {
		t.Fatal(err)
	}
	p, err = Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != newKey || p.KeyName != "new" || p.KeyProtocol != Chat || p.KeyWeight != 1 {
		t.Fatalf("the key given for the new host was dropped: %+v", p)
	}
	if len(p.Keys) != 0 || p.BalanceToken != "" || p.SecretAccessKey != "" || p.AccessKeyID != "" {
		t.Fatalf("old secrets followed the new key to another host: %+v", p)
	}
	if p.Headers["X-Api-Key"] != "" || p.Headers["X-New-Key"] != "new-header-secret-0123456789" || p.Headers["X-Team"] != "plain" {
		t.Fatalf("headers after the move: %+v, want the new key header and the plain one", p.Headers)
	}

	// a scheme change is another place too: http and https are not the same
	// address to send a key to
	p.Chat = "https://127.0.0.1:4321/v1"
	if err := saveMoved(*p); err != nil {
		t.Fatal(err)
	}
	if p, err = Find("relay"); err != nil || p.Key != "" || p.Headers["X-New-Key"] != "" || p.Headers["X-Team"] != "plain" {
		t.Fatalf("an http to https move kept the key or its header: %+v %v", p, err)
	}
}

// A copy of a provider at the same host is the same account: its key, the
// other keys, the balance token and the access key come along. A copy put
// on another host gets none of them.
func TestAddCopyKeepsSecretsOnlyAtTheSameHost(t *testing.T) {
	keepSecretsHome(t)
	const key, spare = "sk-main-0123456789", "sk-spare-0123456789"
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1234/v1", Key: key,
		Keys: []KeyAccount{{Key: spare}}, BalanceToken: "balance-0123456789",
		AccessKeyID: "AK-old", SecretAccessKey: "SK-old-0123456789",
		Headers: map[string]string{"X-Api-Key": "header-secret-0123456789", "X-Team": "plain"},
		Models:  []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	// another path on the same host is the same provider's account; the
	// copy form sends the saved headers back
	formHeaders := map[string]string{"X-Api-Key": "header-secret-0123456789", "X-Team": "plain"}
	id, err := AddCopy(Provider{ID: "relay-copy", Name: "Relay copy", Chat: "http://127.0.0.1:1234/v1-other",
		Headers: formHeaders, Models: []string{"m"}}, "relay")
	if err != nil {
		t.Fatal(err)
	}
	copy, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if copy.Key != key || len(copy.Keys) != 1 || copy.Keys[0].Key != spare || copy.BalanceToken != "balance-0123456789" ||
		copy.AccessKeyID != "AK-old" || copy.SecretAccessKey != "SK-old-0123456789" ||
		copy.Headers["X-Api-Key"] != "header-secret-0123456789" || copy.Headers["X-Team"] != "plain" {
		t.Fatalf("a same-host copy lost the account's secrets: %+v", copy)
	}
	// another host is another address: none of them is copied there, the
	// old host's secret header included
	id, err = AddCopy(Provider{ID: "relay-elsewhere", Name: "Relay elsewhere", Chat: "http://127.0.0.1:4321/v1",
		Headers: map[string]string{"X-Api-Key": "header-secret-0123456789", "X-Team": "plain"}, Models: []string{"m"}}, "relay")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if elsewhere.Key != "" || len(elsewhere.Keys) != 0 || elsewhere.BalanceToken != "" ||
		elsewhere.AccessKeyID != "" || elsewhere.SecretAccessKey != "" || elsewhere.Headers["X-Api-Key"] != "" || elsewhere.Headers["X-Team"] != "plain" {
		t.Fatalf("a copy at another host carried the source's secrets: %+v", elsewhere)
	}
	// and the source is as it was
	src, err := Find("relay")
	if err != nil || src.Key != key || !slices.Equal(src.Keys, []KeyAccount{{Key: spare}}) {
		t.Fatalf("the copy changed the source: %+v %v", src, err)
	}
}

// A restore or a sync brings a provider from another computer. Its key was
// made for the address it names; where that is another scheme or host than
// the provider here, neither here's key nor a key the backup carried from
// here is sent there. At the same host, a keyless copy still keeps here's.
func TestRestoreAndMirrorKeepSecretsOnlyAtTheSameHost(t *testing.T) {
	for _, op := range []struct {
		name string
		put  func([]Provider) error
	}{
		{"restore", func(ps []Provider) error { _, _, err := Restore(ps); return err }},
		{"mirror", func(ps []Provider) error { return Mirror(ps, nil) }},
	} {
		t.Run(op.name, func(t *testing.T) {
			for _, c := range []struct {
				name     string
				chat     string
				carried  Provider
				wantKey  string
				wantKeys int
				wantTok  string
				wantAK   string
				wantSK   string
				wantHdr  string
			}{
				{"keyless at another host", "https://new.example.com/v1", Provider{}, "", 0, "", "", "", ""},
				{"here's key carried to another host", "https://new.example.com/v1",
					Provider{Key: "sk-here-0123456789", Keys: []KeyAccount{{Key: "sk-spare-0123456789"}}, BalanceToken: "balance-here", AccessKeyID: "AK-here", SecretAccessKey: "SK-here-0123456789", Headers: map[string]string{"X-Api-Key": "header-secret-here"}}, "", 0, "", "", "", ""},
				{"a new key at another host", "https://new.example.com/v1",
					Provider{Key: "sk-new-0123456789", AccessKeyID: "AK-new", SecretAccessKey: "SK-new-0123456789"}, "sk-new-0123456789", 0, "", "AK-new", "SK-new-0123456789", ""},
				{"keyless at the same host", "https://old.example.com/v2", Provider{}, "sk-here-0123456789", 1, "balance-here", "AK-here", "SK-here-0123456789", "header-secret-here"},
			} {
				t.Run(c.name, func(t *testing.T) {
					keepSecretsHome(t)
					here := Provider{ID: "relay", Name: "Here", Chat: "https://old.example.com/v1",
						Key: "sk-here-0123456789", Keys: []KeyAccount{{Key: "sk-spare-0123456789"}},
						BalanceToken: "balance-here", AccessKeyID: "AK-here", SecretAccessKey: "SK-here-0123456789",
						Headers: map[string]string{"X-Api-Key": "header-secret-here", "X-Team": "plain"}}
					if err := Save(here); err != nil {
						t.Fatal(err)
					}
					in := c.carried
					in.ID, in.Name, in.Chat = "relay", "Synced", c.chat
					if err := op.put([]Provider{in}); err != nil {
						t.Fatal(err)
					}
					ps, err := Stored()
					if err != nil {
						t.Fatal(err)
					}
					if len(ps) != 1 {
						t.Fatalf("providers: %+v", ps)
					}
					got := ps[0]
					if got.Key != c.wantKey || len(got.Keys) != c.wantKeys || got.BalanceToken != c.wantTok ||
						got.AccessKeyID != c.wantAK || got.SecretAccessKey != c.wantSK || got.Headers["X-Api-Key"] != c.wantHdr {
						t.Fatalf("merged %+v, want key %q, %d keys, token %q, access %q, secret %q, header %q",
							got, c.wantKey, c.wantKeys, c.wantTok, c.wantAK, c.wantSK, c.wantHdr)
					}
					if got.Chat != c.chat {
						t.Fatalf("address %q, want the incoming one %q", got.Chat, c.chat)
					}
				})
			}
		})
	}
}

// A provider saved before its preset's vendor moved an endpoint is at the
// new one when it is read (moveEndpoints). Its next save, the address
// untouched, is no move: the key stays.
func TestSaveKeepsTheKeyAfterAPresetMovedItsEndpoint(t *testing.T) {
	keepSecretsHome(t)
	const key = "sk-tp-0123456789"
	// providers.json as an older magpie wrote it, before Tencent Cloud's
	// Token Plan 个人版 left api.lkeap.cloud.tencent.com
	if err := mutate(func(f *file) (bool, error) {
		f.Providers = append(f.Providers, Provider{ID: "tc", Name: "Tencent Cloud", Preset: "tencent-cloud",
			Chat: "https://api.lkeap.cloud.tencent.com/plan/v3", Anthropic: "https://api.lkeap.cloud.tencent.com/plan/anthropic",
			Key: key, Models: []string{"m"}})
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("tc")
	if err != nil {
		t.Fatal(err)
	}
	if p.Chat != "https://tokenhub.tencentmaas.com/plan/v3" {
		t.Fatalf("the saved provider was not read at the preset's address: %+v", p)
	}
	if err := Save(*p); err != nil {
		t.Fatalf("an untouched provider after the preset moved: %v", err)
	}
	if p, err = Find("tc"); err != nil || p.Key != key {
		t.Fatalf("an untouched provider lost its key: %+v %v", p, err)
	}
}

// Bailian's workspace is a label of the preset's own host: moving it (or
// the region) is not a move to another host, and the key stays. A host
// that is not the preset's still moves.
func TestSaveKeepsTheKeyAcrossAPresetWorkspace(t *testing.T) {
	keepSecretsHome(t)
	pr := Preset("bailian-decision")
	if pr == nil || len(pr.Regions) < 3 {
		t.Fatal("bailian-decision's regions are gone")
	}
	const key = "sk-ws-0123456789"
	decide := func(raw, workspace string) string {
		return strings.ReplaceAll(raw, WorkspaceID, workspace)
	}
	if err := saveMoved(Provider{ID: "bailian", Name: "Bailian", Preset: "bailian-decision",
		Decide: decide(pr.Regions[0].Decide, "ws-one"), Key: key, Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	// another workspace of the same region, then another region
	p, err := Find("bailian")
	if err != nil {
		t.Fatal(err)
	}
	p.Decide = decide(pr.Regions[0].Decide, "ws-two")
	if err := saveMoved(*p); err != nil {
		t.Fatalf("a workspace move within the preset: %v", err)
	}
	p, err = Find("bailian")
	if err != nil {
		t.Fatal(err)
	}
	p.Decide = decide(pr.Regions[1].Decide, "ws-two")
	if err := saveMoved(*p); err != nil {
		t.Fatalf("a region move within the preset: %v", err)
	}
	if p, err = Find("bailian"); err != nil || p.Key != key {
		t.Fatalf("a preset workspace dropped the key: %+v %v", p, err)
	}
	// a host that is not the preset's is another address: the key does not
	// follow it, and a public one without a new key is refused
	p.Decide = "https://relay.example/v1"
	if err := saveMoved(*p); err == nil {
		t.Fatal("the key moved to a relay host")
	}
}
