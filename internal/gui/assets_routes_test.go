package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	assetstore "github.com/yetone/magpie/internal/assets"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/settings"
)

// guiAsset is an asset as the page sends one: every required value, a
// price, and the key named rather than kept.
func guiAsset(id string) assetstore.Asset {
	return assetstore.Asset{
		ID:     id,
		Name:   "Box " + id,
		Kind:   "vm",
		Vendor: "Oracle Cloud",
		Status: "active",
		Access: assetstore.Access{Auth: "token", KeyRef: "providers.json#oracle"},
		Specs:  assetstore.Specs{CPU: "1", Models: []string{"m1"}},
		Billing: assetstore.Billing{
			Charge:    "subscription",
			Term:      "periodic",
			Price:     "5.00",
			Currency:  "USD",
			Unit:      "month",
			Balance:   "8.20",
			Keepalive: "none",
			Idle:      "stays",
		},
	}
}

func assetsPostJSON(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", path, bytes.NewReader(b)))
	return rec
}

func assetsGetJSON(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

// The page's ledger is saved and read back whole, and a save the store
// refuses is a 400 with nothing written.
func TestAssetsSaveAndRead(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)

	rec := assetsGetJSON(t, h, "/api/assets")
	if rec.Code != 200 {
		t.Fatalf("GET /api/assets = %d %s", rec.Code, rec.Body)
	}
	var empty assetstore.View
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	if len(empty.Assets) != 0 || empty.Unread != "" {
		t.Fatalf("an absent ledger = %+v, want empty and read", empty)
	}

	rec = assetsPostJSON(t, h, "/api/assets/save", map[string]any{"old": "", "asset": guiAsset("oracle")})
	if rec.Code != 200 {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	v, err := assetstore.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Assets) != 1 || v.Assets[0].ID != "oracle" {
		t.Fatalf("ledger after save = %+v", v.Assets)
	}
	if got := v.Assets[0]; got.Billing.Price != "5.00" || got.Specs.Models[0] != "m1" || got.Access.KeyRef != "providers.json#oracle" {
		t.Errorf("saved asset = %+v", got)
	}

	bad := guiAsset("fixed")
	bad.Billing.Term = "fixed"
	bad.Billing.ExpiresAt = ""
	rec = assetsPostJSON(t, h, "/api/assets/save", map[string]any{"old": "", "asset": bad})
	if rec.Code != 400 {
		t.Fatalf("a fixed term with no expiry = %d %s, want 400", rec.Code, rec.Body)
	}
	rec = assetsPostJSON(t, h, "/api/assets/save", map[string]any{"old": "", "asset": "not an asset"})
	if rec.Code != 400 {
		t.Fatalf("a bad body = %d, want 400", rec.Code)
	}
	if v, _ := assetstore.Read(); len(v.Assets) != 1 {
		t.Fatalf("a refused save changed the ledger: %+v", v.Assets)
	}
}

// Archive and restore are the store's: an asset archived here comes back to
// the status it had, and one archived by hand has none to come back to.
func TestAssetsArchiveRestore(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)
	if _, err := assetstore.Save("", guiAsset("oracle")); err != nil {
		t.Fatal(err)
	}

	rec := assetsPostJSON(t, h, "/api/assets/archive", map[string]any{"id": "oracle"})
	if rec.Code != 200 {
		t.Fatalf("archive = %d %s", rec.Code, rec.Body)
	}
	var v assetstore.View
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Assets) != 1 || v.Assets[0].Status != "archived" {
		t.Fatalf("archive answered %+v", v.Assets)
	}

	rec = assetsPostJSON(t, h, "/api/assets/archive", map[string]any{"id": "oracle", "restore": true})
	if rec.Code != 200 {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v.Assets[0].Status != "active" {
		t.Fatalf("restored status = %q, want active", v.Assets[0].Status)
	}

	typed := guiAsset("typed")
	typed.Status = "archived"
	if _, err := assetstore.Save("", typed); err != nil {
		t.Fatal(err)
	}
	rec = assetsPostJSON(t, h, "/api/assets/archive", map[string]any{"id": "typed", "restore": true})
	if rec.Code != 400 {
		t.Fatalf("restoring an asset archived by hand = %d %s, want 400", rec.Code, rec.Body)
	}
}

// Delete first answers what still names the asset, and a confirmed one
// removes the row only: the snapshot file and the vendor's account stay.
func TestAssetsDelete(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)
	a := guiAsset("oracle")
	a.Links = assetstore.Links{ProviderID: "runpod", AgentIDs: []string{"codex"}}
	if _, err := assetstore.Save("", a); err != nil {
		t.Fatal(err)
	}
	if _, err := assetstore.RecordSnapshot("oracle", false, assetstore.SnapshotInput{}); err != nil {
		t.Fatal(err)
	}

	rec := assetsPostJSON(t, h, "/api/assets/delete", map[string]any{"id": "oracle"})
	if rec.Code != 200 {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	var res assetstore.DeleteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Deleted {
		t.Fatal("an unconfirmed delete removed the asset")
	}
	if len(res.Links) != 2 {
		t.Errorf("links = %v, want the provider and the agent", res.Links)
	}
	if v, _ := assetstore.Read(); len(v.Assets) != 1 {
		t.Fatal("an unconfirmed delete removed the asset")
	}

	rec = assetsPostJSON(t, h, "/api/assets/delete", map[string]any{"id": "oracle", "confirm": true})
	if rec.Code != 200 {
		t.Fatalf("confirmed delete = %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Deleted {
		t.Fatal("a confirmed delete kept the asset")
	}
	if v, _ := assetstore.Read(); len(v.Assets) != 0 {
		t.Fatal("a confirmed delete kept the asset")
	}
	if _, err := os.Stat(filepath.Join(settings.Dir(), "assets-snapshots", "oracle.jsonl")); err != nil {
		t.Errorf("the snapshot file went with the row: %v", err)
	}
}

// A snapshot can't be asked for with no asset, nor with values for every
// asset at once; one asset's takes its stored balance and records unknown
// health, and the day's history is one point.
func TestAssetsSnapshot(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)
	a := guiAsset("oracle")
	a.Billing.ExpiresAt = "2026-12-31T00:00:00Z"
	if _, err := assetstore.Save("", a); err != nil {
		t.Fatal(err)
	}

	if rec := assetsPostJSON(t, h, "/api/assets/snapshot", map[string]any{}); rec.Code != 400 {
		t.Fatalf("a snapshot of no asset = %d, want 400", rec.Code)
	}
	if rec := assetsPostJSON(t, h, "/api/assets/snapshot", map[string]any{"all": true, "balance": "1.00"}); rec.Code != 400 {
		t.Fatalf("all with a balance = %d, want 400", rec.Code)
	}

	rec := assetsPostJSON(t, h, "/api/assets/snapshot", map[string]any{"id": "oracle"})
	if rec.Code != 200 {
		t.Fatalf("snapshot = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		assetstore.View
		Recorded int `json:"recorded"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Recorded != 1 || out.Health["oracle"] != "unknown" {
		t.Fatalf("snapshot answered recorded=%d health=%q", out.Recorded, out.Health["oracle"])
	}

	rec = assetsGetJSON(t, h, "/api/assets/snapshots?id=oracle&days=30")
	if rec.Code != 200 {
		t.Fatalf("snapshots = %d %s", rec.Code, rec.Body)
	}
	var hist struct {
		Snapshots []assetstore.Snapshot `json:"snapshots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
		t.Fatal(err)
	}
	if len(hist.Snapshots) != 1 {
		t.Fatalf("history = %+v, want today", hist.Snapshots)
	}
	if s := hist.Snapshots[0]; s.Balance != "8.20" || s.ExpiresAt != "2026-12-31T00:00:00Z" || s.Health != "unknown" {
		t.Errorf("snapshot = %+v, want the asset's balance and expiry, health unknown", s)
	}

	if rec := assetsPostJSON(t, h, "/api/assets/snapshot", map[string]any{"id": "oracle", "health": "ok"}); rec.Code != 200 {
		t.Fatalf("second snapshot = %d %s", rec.Code, rec.Body)
	}
	if rec := assetsGetJSON(t, h, "/api/assets/snapshots?id=oracle"); rec.Code != 200 {
		t.Fatalf("snapshots = %d %s", rec.Code, rec.Body)
	} else if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil {
		t.Fatal(err)
	}
	if len(hist.Snapshots) != 1 || hist.Snapshots[0].Health != "ok" {
		t.Errorf("the day's history = %+v, want one point, ok", hist.Snapshots)
	}
	if rec := assetsGetJSON(t, h, "/api/assets/snapshots"); rec.Code != 400 {
		t.Fatalf("snapshots with no id = %d, want 400", rec.Code)
	}
}

// A ledger that can't be parsed is a 200 that says unknown, and a save
// refuses without changing a byte.
func TestAssetsUnread(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)
	if _, err := assetstore.Save("", guiAsset("oracle")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(settings.Dir(), "assets.json")
	filememo.Forget()
	if err := os.WriteFile(path, []byte(`{"assets": [ this is not json`), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := assetsGetJSON(t, h, "/api/assets")
	if rec.Code != 200 {
		t.Fatalf("a broken ledger = %d %s, want 200 with unread", rec.Code, rec.Body)
	}
	var v assetstore.View
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v.Unread == "" || len(v.Assets) != 0 {
		t.Fatalf("a broken ledger answered %+v, want unread and no assets", v)
	}

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rec = assetsPostJSON(t, h, "/api/assets/save", map[string]any{"old": "", "asset": guiAsset("other")})
	if rec.Code != 400 {
		t.Fatalf("save over a broken ledger = %d, want 400", rec.Code)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a refused save changed the broken file")
	}
}
