package assets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
)

// sample is an asset as the page saves one: every enum set, a price and a
// balance, and a key named rather than kept.
func sample(id string) Asset {
	return Asset{
		ID:     id,
		Name:   "Box " + id,
		Kind:   "vm",
		Vendor: "Oracle Cloud",
		Region: "ap-tokyo-1",
		Status: "active",
		Desc:   "A small VM",
		Access: Access{
			Console:   "https://cloud.example/console",
			API:       "https://api.example/v1",
			SSH:       "example.com:22",
			Protocols: []string{"openai"},
			Auth:      "token",
			KeyRef:    "providers.json#oracle",
			Account:   "a***@example.com",
		},
		Specs: Specs{CPU: "1", MemoryGB: 2, DiskGB: 50, OS: "Ubuntu 26.04", Models: []string{"m1"}},
		Billing: Billing{
			Charge:      "subscription",
			Term:        "periodic",
			Price:       "5.00",
			Currency:    "USD",
			Unit:        "month",
			Balance:     "8.20",
			BalanceUnit: "credits",
			Keepalive:   "none",
			Idle:        "stays",
		},
		Purposes: []string{"gateway-upstream"},
		Links:    Links{ProviderID: "oracle"},
		Tags:     []string{"tokyo"},
	}
}

// reset gives a test an empty magpie folder, and forgets what the shared
// reader remembers of the last one.
func reset(t *testing.T) {
	t.Helper()
	filememo.Forget()
	if err := os.RemoveAll(settings.Dir()); err != nil {
		t.Fatal(err)
	}
}

func mustSave(t *testing.T, old string, a Asset) View {
	t.Helper()
	v, err := Save(old, a)
	if err != nil {
		t.Fatalf("Save(%q, %q): %v", old, a.ID, err)
	}
	return v
}

func assetIn(t *testing.T, v View, id string) Asset {
	t.Helper()
	for _, a := range v.Assets {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("asset %q is not in the view", id)
	return Asset{}
}

func mustRead(t *testing.T) View {
	t.Helper()
	v, err := Read()
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return v
}

func writeRaw(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A save refuses what the page could otherwise store: an unknown enum, a
// fixed term with no expiry, a balance term with no unit, a price that is
// not a decimal, a time with no zone.
func TestSaveValidatesAnAsset(t *testing.T) {
	reset(t)
	cases := []struct {
		name string
		make func(a *Asset)
	}{
		{"id is not a slug", func(a *Asset) { a.ID = "Oracle Cloud" }},
		{"name is empty", func(a *Asset) { a.Name = "  " }},
		{"vendor is empty", func(a *Asset) { a.Vendor = "" }},
		{"kind", func(a *Asset) { a.Kind = "vps" }},
		{"status", func(a *Asset) { a.Status = "gone" }},
		{"auth", func(a *Asset) { a.Access.Auth = "password" }},
		{"protocol", func(a *Asset) { a.Access.Protocols = []string{"ws"} }},
		{"charge", func(a *Asset) { a.Billing.Charge = "rent" }},
		{"term", func(a *Asset) { a.Billing.Term = "weekly" }},
		{"unit", func(a *Asset) { a.Billing.Unit = "day" }},
		{"keepalive", func(a *Asset) { a.Billing.Keepalive = "cron" }},
		{"idle", func(a *Asset) { a.Billing.Idle = "hibernate" }},
		{"card", func(a *Asset) { a.Billing.Card = "maybe" }},
		{"supply", func(a *Asset) { a.Billing.Supply = "maybe" }},
		{"price", func(a *Asset) { a.Billing.Price = "1.2.3" }},
		{"balance", func(a *Asset) { a.Billing.Balance = "8,20" }},
		{"expiry has no zone", func(a *Asset) { a.Billing.ExpiresAt = "2026-12-01T00:00:00" }},
		{"verified has no zone", func(a *Asset) { a.Access.VerifiedAt = "11/20 10:42" }},
		{"console is not a web address", func(a *Asset) { a.Access.Console = "cloud.example" }},
		{"api is not a web address", func(a *Asset) { a.Access.API = "ftp://api.example" }},
		{"fixed term has no expiry", func(a *Asset) {
			a.Billing.Term, a.Billing.ExpiresAt = "fixed", ""
		}},
		{"balance term has no unit", func(a *Asset) {
			a.Billing.Term, a.Billing.BalanceUnit = "balance", ""
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := sample("oracle")
			c.make(&a)
			if _, err := Save("", a); err == nil {
				t.Fatalf("Save accepted %s", c.name)
			}
			if _, err := os.Stat(path()); !os.IsNotExist(err) {
				t.Fatalf("a refused save wrote %s", path())
			}
		})
	}
}

// A ledger that doesn't parse is unknown, not empty: the page is told so,
// and a save refuses rather than writing over it. A file from a newer
// magpie is the same.
func TestReadIsUnknownNotEmpty(t *testing.T) {
	reset(t)
	if v := mustRead(t); len(v.Assets) != 0 || v.Unread != "" {
		t.Fatalf("an absent ledger = %+v, want empty and read", v)
	}
	if _, err := os.Stat(path()); !os.IsNotExist(err) {
		t.Fatal("Read made assets.json")
	}
	mustSave(t, "", sample("oracle"))

	writeRaw(t, path(), `{"assets": [`)
	v := mustRead(t)
	if v.Unread == "" || !strings.Contains(v.Unread, "assets.json") {
		t.Fatalf("a broken ledger = %+v, want it unread and named", v)
	}
	if len(v.Assets) != 0 {
		t.Fatalf("a broken ledger showed %d assets", len(v.Assets))
	}
	before, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Save("", sample("other")); err == nil {
		t.Fatal("Save wrote over a ledger it couldn't read")
	}
	after, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a refused save changed the broken file")
	}

	writeRaw(t, path(), `{"schema": 99, "assets": []}`)
	if v := mustRead(t); v.Unread == "" {
		t.Fatal("a ledger from a newer magpie was read as empty")
	}
	if _, err := Save("", sample("oracle")); err == nil {
		t.Fatal("Save wrote a ledger from a newer magpie")
	}
}

// snapshots take an asset's stored balance and expiry when none is given,
// and record health as unknown unless the user says otherwise.
func TestSnapshotDefaults(t *testing.T) {
	reset(t)
	mustSave(t, "", sample("oracle"))
	n, err := RecordSnapshot("oracle", false, SnapshotInput{})
	if err != nil || n != 1 {
		t.Fatalf("RecordSnapshot = %d, %v, want 1", n, err)
	}
	snaps, err := Snapshots("oracle", 0)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("Snapshots = %+v, %v", snaps, err)
	}
	s := snaps[0]
	if s.Day != time.Now().Format(dayFormat) || s.Source != manual {
		t.Errorf("snapshot = %+v, want today from %q", s, manual)
	}
	if s.Balance != "8.20" || s.ExpiresAt != "" {
		t.Errorf("snapshot balance/expiry = %q/%q, want the asset's", s.Balance, s.ExpiresAt)
	}
	if s.Health != HealthUnknown {
		t.Errorf("health = %q, want %q", s.Health, HealthUnknown)
	}
	if v := mustRead(t); v.Health["oracle"] != HealthUnknown {
		t.Errorf("view health = %q, want %q", v.Health["oracle"], HealthUnknown)
	}

	if _, err := RecordSnapshot("oracle", false, SnapshotInput{Balance: "2.00", Health: "ok"}); err != nil {
		t.Fatal(err)
	}
	snaps, err = Snapshots("oracle", 0)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("a second snapshot the same day = %+v, %v", snaps, err)
	}
	if snaps[0].Balance != "2.00" || snaps[0].Health != "ok" {
		t.Errorf("a day's last snapshot = %+v, want 2.00 and ok", snaps[0])
	}
	if v := mustRead(t); v.Health["oracle"] != "ok" {
		t.Errorf("view health = %q, want ok", v.Health["oracle"])
	}
}

// all records each asset's own numbers, and none of an archived one. A
// value given with all is refused: one asset's balance is not another's.
func TestSnapshotAllUsesEachAssetsOwnValues(t *testing.T) {
	reset(t)
	one := sample("one")
	one.Billing.Balance = "1.00"
	two := sample("two")
	two.Billing.Balance = "2.00"
	old := sample("old")
	old.Status = archivedStatus
	mustSave(t, "", one)
	mustSave(t, "", two)
	mustSave(t, "", old)

	n, err := RecordSnapshot("", true, SnapshotInput{})
	if err != nil || n != 2 {
		t.Fatalf("RecordSnapshot all = %d, %v, want 2", n, err)
	}
	for id, want := range map[string]string{"one": "1.00", "two": "2.00"} {
		snaps, err := Snapshots(id, 0)
		if err != nil || len(snaps) != 1 {
			t.Fatalf("%s: %+v, %v", id, snaps, err)
		}
		if snaps[0].Balance != want || snaps[0].Health != HealthUnknown {
			t.Errorf("%s snapshot = %+v, want balance %s and unknown", id, snaps[0], want)
		}
	}
	if snaps, _ := Snapshots("old", 0); len(snaps) != 0 {
		t.Errorf("an archived asset got %d snapshots", len(snaps))
	}
}

// The input a snapshot accepts, and the combinations that name no asset.
func TestSnapshotInputIsChecked(t *testing.T) {
	reset(t)
	mustSave(t, "", sample("oracle"))
	cases := []struct {
		name string
		id   string
		all  bool
		in   SnapshotInput
	}{
		{"no asset", "", false, SnapshotInput{}},
		{"both", "oracle", true, SnapshotInput{}},
		{"all with a balance", "", true, SnapshotInput{Balance: "1.00"}},
		{"all with health", "", true, SnapshotInput{Health: "ok"}},
		{"balance", "oracle", false, SnapshotInput{Balance: "1.2.3"}},
		{"expiry has no zone", "oracle", false, SnapshotInput{ExpiresAt: "2026-12-01T00:00:00"}},
		{"health", "oracle", false, SnapshotInput{Health: "green"}},
		{"day", "oracle", false, SnapshotInput{Day: "2026/12/01"}},
		{"unknown asset", "missing", false, SnapshotInput{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := RecordSnapshot(c.id, c.all, c.in); err == nil {
				t.Fatalf("RecordSnapshot accepted %s", c.name)
			}
		})
	}
	if _, err := os.Stat(snapshotPath("oracle")); !os.IsNotExist(err) {
		t.Fatal("a refused snapshot wrote a file")
	}
}

// The window is days of calendar, a day recorded twice is one point, and
// the order is oldest first.
func TestSnapshotsWindowAndDays(t *testing.T) {
	reset(t)
	mustSave(t, "", sample("oracle"))
	today := time.Now()
	old := today.AddDate(0, 0, -40).Format(dayFormat)
	recent := today.AddDate(0, 0, -2).Format(dayFormat)
	now := today.Format(dayFormat)
	n, err := appendSnapshots(map[string][]Snapshot{"oracle": {
		{Day: old, Source: manual, Health: "ok"},
		{Day: recent, Source: manual, Health: "warn"},
		{Day: now, Source: manual, Health: "bad"},
		{Day: now, Source: manual, Health: "ok"},
	}})
	if err != nil || n != 4 {
		t.Fatalf("appendSnapshots = %d, %v", n, err)
	}
	snaps, err := Snapshots("oracle", 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 2 || snaps[0].Day != recent || snaps[1].Day != now {
		t.Fatalf("last 30 days = %+v, want %s then %s", snaps, recent, now)
	}
	if snaps[1].Health != "ok" {
		t.Errorf("a day's last snapshot = %+v, want ok", snaps[1])
	}
	snaps, err = Snapshots("oracle", 60)
	if err != nil || len(snaps) != 3 {
		t.Fatalf("last 60 days = %+v, %v, want 3 days", snaps, err)
	}
	if snaps, err = Snapshots("oracle", -1); err != nil || len(snaps) != 2 {
		t.Fatalf("no days = %+v, %v, want the 30-day window", snaps, err)
	}
}

// A line of one asset's snapshot file that can't be read leaves that asset
// unknown and no other.
func TestBadSnapshotLineMarksOnlyThatAsset(t *testing.T) {
	reset(t)
	mustSave(t, "", sample("one"))
	mustSave(t, "", sample("two"))
	if _, err := RecordSnapshot("one", false, SnapshotInput{Health: "ok"}); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordSnapshot("two", false, SnapshotInput{Health: "warn"}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(snapshotPath("one"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("not a snapshot\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	v := mustRead(t)
	if v.Health["one"] != HealthUnknown {
		t.Errorf("an asset with a broken line = %q, want unknown", v.Health["one"])
	}
	if v.Health["two"] != "warn" {
		t.Errorf("the other asset = %q, want its own warn", v.Health["two"])
	}
}

// Recording snapshots writes the snapshot files and nothing else: no
// agent's config, no library file, not even the ledger.
func TestSnapshotsLeaveOtherFilesAlone(t *testing.T) {
	reset(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cliDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(cliDir, "settings.json")
	if err := os.WriteFile(cli, []byte(`{"model":"opus"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mustSave(t, "", sample("oracle"))
	ledgerBefore, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	before := stamps(t, home, settings.Dir())

	for i := 0; i < 100; i++ {
		if _, err := RecordSnapshot("oracle", false, SnapshotInput{}); err != nil {
			t.Fatal(err)
		}
	}
	after := stamps(t, home, settings.Dir())
	if len(before) != len(after) {
		t.Fatalf("files changed: %d then %d", len(before), len(after))
	}
	for p, was := range before {
		if after[p] != was {
			t.Errorf("%s changed: %s -> %s", p, was, after[p])
		}
	}
	ledgerAfter, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ledgerBefore, ledgerAfter) {
		t.Error("a snapshot rewrote assets.json")
	}
	if b, err := os.ReadFile(cli); err != nil || string(b) != `{"model":"opus"}` {
		t.Fatalf("an agent's file = %q, %v: a snapshot touched it", b, err)
	}
}

// stamps is every file under root but skip, by size and modification time.
func stamps(t *testing.T, root, skip string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && filepath.Clean(p) == filepath.Clean(skip) {
			return fs.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out[p] = fmt.Sprintf("%d/%d", fi.Size(), fi.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A change is appended, never written over: the price before is in the
// history after the price after is saved.
func TestSaveAppendsHistory(t *testing.T) {
	reset(t)
	mustSave(t, "", sample("oracle"))
	next := sample("oracle")
	next.Billing.Price = "8.20"
	mustSave(t, "oracle", next)

	a := assetIn(t, mustRead(t), "oracle")
	if a.Billing.Price != "8.20" {
		t.Fatalf("price = %q, want the new one", a.Billing.Price)
	}
	var found *Change
	for i := range a.History {
		if a.History[i].Field == "billing.price" {
			found = &a.History[i]
		}
	}
	if found == nil {
		t.Fatalf("history = %+v, want the price change", a.History)
	}
	if found.From != "5.00" || found.To != "8.20" || found.At == "" {
		t.Errorf("price change = %+v, want 5.00 -> 8.20 with a time", *found)
	}
}

// The history stops at maxHistory, keeping the newest.
func TestHistoryKeepsTheLastHundred(t *testing.T) {
	reset(t)
	mustSave(t, "", sample("oracle"))
	for i := 0; i < 105; i++ {
		a := sample("oracle")
		a.Billing.Price = fmt.Sprintf("%d.00", i+6)
		mustSave(t, "oracle", a)
	}
	a := assetIn(t, mustRead(t), "oracle")
	if len(a.History) != maxHistory {
		t.Fatalf("history = %d changes, want %d", len(a.History), maxHistory)
	}
	last := a.History[len(a.History)-1]
	if last.Field != "billing.price" || last.To != "110.00" {
		t.Errorf("newest change = %+v, want the last price", last)
	}
}

// delete says what still names the asset before it removes anything, and
// removing the row leaves the vendor's things alone.
func TestDeleteListsLinksFirst(t *testing.T) {
	reset(t)
	a := sample("oracle")
	a.Links = Links{ProviderID: "runpod", ModelIDs: []string{"m1"}, AgentIDs: []string{"codex"}, PluginIDs: []string{"library"}, MCP: "search"}
	mustSave(t, "", a)
	if _, err := RecordSnapshot("oracle", false, SnapshotInput{}); err != nil {
		t.Fatal(err)
	}

	res, err := Delete("oracle", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted {
		t.Fatal("delete removed the asset without confirm")
	}
	if len(res.Links) != 5 {
		t.Errorf("links = %v, want the provider, model, agent, plugin and mcp", res.Links)
	}
	if len(mustRead(t).Assets) != 1 {
		t.Fatal("an unconfirmed delete removed the asset")
	}

	res, err = Delete("oracle", true)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Deleted || len(mustRead(t).Assets) != 0 {
		t.Fatal("a confirmed delete kept the asset")
	}
	if _, err := os.Stat(snapshotPath("oracle")); err != nil {
		t.Errorf("the snapshot file went with the row: %v", err)
	}
	if _, err := Delete("oracle", true); err == nil {
		t.Fatal("deleting an asset that isn't there was accepted")
	}
}

// Archiving is reversible to the status it had, and nothing else: an asset
// the user typed as archived has nothing to come back to.
func TestArchiveRestore(t *testing.T) {
	reset(t)
	mustSave(t, "", sample("oracle"))

	v, err := Archive("oracle", false)
	if err != nil {
		t.Fatal(err)
	}
	a := assetIn(t, v, "oracle")
	if a.Status != archivedStatus {
		t.Fatalf("status = %q, want archived", a.Status)
	}
	if len(a.History) != 1 || a.History[0].Field != "status" || a.History[0].From != "active" || a.History[0].To != archivedStatus {
		t.Fatalf("archive history = %+v, want active -> archived", a.History)
	}
	if v, err = Archive("oracle", false); err != nil {
		t.Fatal(err)
	}
	if got := assetIn(t, v, "oracle").History; len(got) != 1 {
		t.Errorf("archiving twice history = %+v, want one change", got)
	}

	v, err = Archive("oracle", true)
	if err != nil {
		t.Fatal(err)
	}
	a = assetIn(t, v, "oracle")
	if a.Status != "active" {
		t.Fatalf("restored status = %q, want active", a.Status)
	}
	if len(a.History) != 2 || a.History[1].From != archivedStatus || a.History[1].To != "active" {
		t.Errorf("restore history = %+v, want archived -> active after the archive", a.History)
	}

	typed := sample("typed")
	typed.Status = archivedStatus
	mustSave(t, "", typed)
	if _, err := Archive("typed", true); err == nil {
		t.Fatal("restoring an asset archived by hand was accepted with no status to restore")
	}
}

// The id names the resource: a save can't change it, make a second of it,
// or change one that isn't there.
func TestSaveKeepsTheIDAndCreatedAt(t *testing.T) {
	reset(t)
	mustSave(t, "", sample("oracle"))
	first := assetIn(t, mustRead(t), "oracle")

	renamed := sample("oracle-2")
	if _, err := Save("oracle", renamed); err == nil {
		t.Fatal("a save changed the id")
	}
	if _, err := Save("", sample("oracle")); err == nil {
		t.Fatal("a second asset with the same id was accepted")
	}
	if _, err := Save("missing", sample("missing")); err == nil {
		t.Fatal("saving an asset that isn't there was accepted")
	}

	next := sample("oracle")
	next.Name = "Box renamed"
	next.CreatedAt = "2000-01-01T00:00:00Z" // the caller's, not the ledger's
	mustSave(t, "oracle", next)
	got := assetIn(t, mustRead(t), "oracle")
	if got.CreatedAt != first.CreatedAt {
		t.Errorf("createdAt = %q, want %q", got.CreatedAt, first.CreatedAt)
	}
	if got.UpdatedAt == "" {
		t.Error("updatedAt is empty")
	}
}

// The ledger is sorted by name, so a save of one field moves one row.
func TestSaveSortsByName(t *testing.T) {
	reset(t)
	zeta := sample("zeta")
	zeta.Name = "Zeta"
	alpha := sample("alpha")
	alpha.Name = "Alpha"
	mustSave(t, "", zeta)
	mustSave(t, "", alpha)
	v := mustRead(t)
	if len(v.Assets) != 2 || v.Assets[0].ID != "alpha" || v.Assets[1].ID != "zeta" {
		t.Fatalf("order = %+v, want alpha then zeta", v.Assets)
	}
}

// No secret has a field of its own: a key is named by where it lives, and
// the ledger holds no key, token or password under any name.
func TestSavedLedgerHasNoSecretField(t *testing.T) {
	reset(t)
	a := sample("oracle")
	a.Access.KeyRef = "providers.json#oracle"
	a.Access.Account = "a***@example.com"
	mustSave(t, "", a)
	b, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	secret := []string{"key", "token", "password", "secret", "apikey", "credential"}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				for _, s := range secret {
					if strings.EqualFold(k, s) {
						t.Errorf("the ledger has a %q field", k)
					}
				}
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(doc)
	if !strings.Contains(string(b), `"keyRef": "providers.json#oracle"`) {
		t.Error("the key's place is not kept")
	}
}
