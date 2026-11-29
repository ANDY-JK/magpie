// Package assets keeps the user's ledger of the servers, keys and credits
// they own: what each is, what it costs, when it runs out, and what it is
// used for.
//
// It is a ledger and nothing more. Nothing here reaches a vendor, wakes a
// machine or schedules a check: a balance or an expiry is what the user
// typed, and a snapshot is what the ledger said on a day. It keeps no
// secret either — an asset names where its key lives (Access.KeyRef),
// never the key — and it shares nothing with the library: a snapshot must
// never rewrite an agent's files, so the library's lock and its sync are
// never taken here.
//
// The ledger is settings.Dir()/assets.json; a snapshot is appended to
// settings.Dir()/assets-snapshots/<id>.jsonl. A file that can't be parsed
// is not empty and is never written over: the page says it is unknown, and
// a save refuses.
package assets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/settings"
)

// CurrentSchema is the ledger's model version. A file written by a newer
// magpie is read as unknown and never written back.
const CurrentSchema = 1

// maxHistory is how many changes an asset carries in assets.json; older
// ones fall off the front. A change is a version of the billing too: a
// price changed is still a line here after the next change.
const maxHistory = 100

// defaultSnapshotDays is the window GET /api/assets/snapshots reads when
// the page names none.
const defaultSnapshotDays = 30

// manual is the Source of every snapshot v1 writes: there is no scheduler,
// probe or vendor read behind one.
const manual = "manual"

// Kinds are the shapes an asset can be, as the page offers them.
var Kinds = []string{"ai-pc", "compute", "cloud", "vm", "service", "credit"}

// Statuses are the states the user sets by hand. They are not a snapshot
// and nothing changes them by itself. unknown is in the model's own label
// set, so an imported ledger that says so keeps it.
var Statuses = []string{"draft", "verifying", "active", "limited", "sleeping", "paused", "expired", "blocked", "retired", "archived", "unknown"}

// archivedStatus is what the Archive button writes.
const archivedStatus = "archived"

// Auths are how an asset's key is held. The value itself is never kept:
// KeyRef names where it lives.
var Auths = []string{"oauth", "apikey", "token", "sshkey", "none"}

// Protocols are what an asset can answer.
var Protocols = []string{"openai", "anthropic", "gemini", "ssh", "http", "grpc", "ollama"}

// Charges are how money leaves for an asset.
var Charges = []string{"free", "owned", "subscription", "metered", "prepaid", "points", "trial"}

// Terms are when an asset stops working.
var Terms = []string{"forever", "periodic", "fixed", "balance", "session"}

// Units are what a price is counted in.
var Units = []string{"hour", "month", "token", "call", "request"}

// Keepalives are how an asset is kept from being reclaimed. v1 keeps the
// choice as metadatum only: nothing pings or signs in.
var Keepalives = []string{"none", "ping", "login", "monthly", "request", "impossible"}

// Idles are what happens when an asset is left alone.
var Idles = []string{"stays", "sleep", "stop", "reclaim", "release"}

// Cards are whether a card is needed for an asset.
var Cards = []string{"none", "required", "verified"}

// Supplies are how firmly a vendor promises an asset keeps running.
var Supplies = []string{"committed", "best-effort", "volatile"}

// Healths are what a snapshot can say about an asset. unknown is the
// default: a snapshot records what the user saw, not a reachability test.
// A snapshot file that can't be read leaves its asset unknown too.
var Healths = []string{"ok", "warn", "bad", "unknown"}

// HealthUnknown is a snapshot with no health given, and an asset whose
// snapshots can't be read.
const HealthUnknown = "unknown"

// Asset is one row of the ledger.
type Asset struct {
	Schema     int      `json:"schema"`
	ID         string   `json:"id"` // stable: a new id is a new resource
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Vendor     string   `json:"vendor"`
	Region     string   `json:"region,omitempty"`
	Status     string   `json:"status"`
	StatusNote string   `json:"statusNote,omitempty"`
	Desc       string   `json:"desc,omitempty"`
	Access     Access   `json:"access"`
	Specs      Specs    `json:"specs"`
	Billing    Billing  `json:"billing"`
	Purposes   []string `json:"purposes,omitempty"`
	Links      Links    `json:"links"`
	Tags       []string `json:"tags,omitempty"`
	Local      bool     `json:"local"`
	CreatedAt  string   `json:"createdAt"`
	UpdatedAt  string   `json:"updatedAt"`
	// History is append-only: one entry per changed field, at most
	// maxHistory of them, newest last.
	History []Change `json:"history,omitempty"`
}

// Access is how the asset is reached. KeyRef names a key's place in
// another file; Account is what the user may show, already masked.
type Access struct {
	Console    string   `json:"console,omitempty"`
	API        string   `json:"api,omitempty"`
	SSH        string   `json:"ssh,omitempty"`
	Protocols  []string `json:"protocols,omitempty"`
	Auth       string   `json:"auth"`
	KeyRef     string   `json:"keyRef,omitempty"`
	Account    string   `json:"account,omitempty"`
	ShowLogin  bool     `json:"showLogin"`
	VerifiedAt string   `json:"verifiedAt,omitempty"`
}

// Specs is what the asset is made of.
type Specs struct {
	CPU         string   `json:"cpu,omitempty"`
	MemoryGB    float64  `json:"memoryGB,omitempty"`
	DiskGB      float64  `json:"diskGB,omitempty"`
	GPU         string   `json:"gpu,omitempty"`
	OS          string   `json:"os,omitempty"`
	Runtime     string   `json:"runtime,omitempty"`
	Models      []string `json:"models,omitempty"`
	Concurrency int      `json:"concurrency,omitempty"`
}

// Billing is what the asset costs and when it stops. Price and Balance are
// decimal strings, never floats; ExpiresAt and ResetAt are texts the user
// typed, ExpiresAt with a zone.
type Billing struct {
	Charge      string `json:"charge"`
	Term        string `json:"term"`
	Price       string `json:"price,omitempty"`
	Currency    string `json:"currency,omitempty"`
	Unit        string `json:"unit,omitempty"`
	Quota       string `json:"quota,omitempty"`
	ResetAt     string `json:"resetAt,omitempty"`
	ExpiresAt   string `json:"expiresAt,omitempty"`
	Balance     string `json:"balance,omitempty"`
	BalanceUnit string `json:"balanceUnit,omitempty"`
	Keepalive   string `json:"keepalive"`
	Idle        string `json:"idle"`
	Card        string `json:"card,omitempty"`
	Supply      string `json:"supply,omitempty"`
	Note        string `json:"note,omitempty"`
}

// Links are what else in magpie the asset is behind. v1 only lists them:
// nothing here is checked against providers.json or an agent.
type Links struct {
	ProviderID string   `json:"providerID,omitempty"`
	ModelIDs   []string `json:"modelIDs,omitempty"`
	AgentIDs   []string `json:"agentIDs,omitempty"`
	PluginIDs  []string `json:"pluginIDs,omitempty"`
	MCP        string   `json:"mcp,omitempty"`
}

// Change is one field changed by hand: a price, a status, a spec. It is
// append-only, so what the user set before is still in the file after the
// next change.
type Change struct {
	At    string `json:"at"`
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
	Why   string `json:"why,omitempty"`
	By    string `json:"by,omitempty"`
	Kind  string `json:"kind,omitempty"`
}

// Snapshot is what the ledger said of one asset on one day.
type Snapshot struct {
	Day       string `json:"day"` // 2006-01-02
	Source    string `json:"source"`
	Balance   string `json:"balance,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	Health    string `json:"health"`
	Note      string `json:"note,omitempty"`
}

// SnapshotInput is what a page asks to record. A zero field means "take it
// from the asset": an id records the asset's stored balance and expiry
// when none is given, and health defaults to unknown.
type SnapshotInput struct {
	Day       string
	Balance   string
	ExpiresAt string
	Health    string
	Note      string
}

// Snapshot days are calendar days, compared as text.
const dayFormat = "2006-01-02"

// View is the Assets page: the ledger, each asset's latest snapshot health,
// and why the file couldn't be read when it couldn't. Unread is working
// well only when empty: the page then has no assets to show and says it
// doesn't know, rather than showing none.
type View struct {
	Assets []Asset           `json:"assets"`
	Health map[string]string `json:"health,omitempty"`
	Unread string            `json:"unread,omitempty"`
}

// DeleteResult answers a delete: what still names the asset, and whether it
// was removed. Without confirm only the links come back, and nothing is
// deleted.
type DeleteResult struct {
	Links   []string `json:"links"`
	Deleted bool     `json:"deleted"`
}

// mu serializes every read and write of the ledger. It is a plain mutex on
// purpose: nothing here calls back into the package (there is no sync to
// rewrite agents' files), so a counting lock would only hide a mistake.
// Nothing that can block runs under it.
var mu sync.Mutex

// ledger is assets.json.
type ledger struct {
	Schema int     `json:"schema"`
	Assets []Asset `json:"assets"`
}

func path() string { return filepath.Join(settings.Dir(), "assets.json") }

func snapshotsDir() string { return filepath.Join(settings.Dir(), "assets-snapshots") }

func snapshotPath(id string) string { return filepath.Join(snapshotsDir(), id+".jsonl") }

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

var decimalRe = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// readLedger reads assets.json. A file that doesn't parse, or one written
// by a newer magpie, comes back as unread: the caller shows it as unknown.
// Any other error is the disk's.
func readLedger() (*ledger, string, error) {
	b, err := edit.Read(path())
	if err != nil {
		return nil, "", err
	}
	l := &ledger{Schema: CurrentSchema}
	if len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, l); err != nil {
			return nil, fmt.Sprintf("%s: %v", path(), err), nil
		}
	}
	if l.Schema > CurrentSchema {
		return nil, fmt.Sprintf("%s: schema %d is newer than this magpie's %d", path(), l.Schema, CurrentSchema), nil
	}
	return l, "", nil
}

// load is readLedger for a change: a file that can't be understood is an
// error, so that nothing is ever written back over what wasn't read.
func load() (*ledger, error) {
	l, unread, err := readLedger()
	if err != nil {
		return nil, err
	}
	if unread != "" {
		return nil, errors.New(unread)
	}
	return l, nil
}

// save writes the ledger: sorted, with every list sorted too, so that a
// save that changed one field changes one line of the file.
func (l *ledger) save() error {
	l.Schema = CurrentSchema
	if l.Assets == nil {
		l.Assets = []Asset{}
	}
	for i := range l.Assets {
		a := &l.Assets[i]
		a.Schema = CurrentSchema
		a.History = capHistory(a.History)
		sort.Strings(a.Access.Protocols)
		sort.Strings(a.Specs.Models)
		sort.Strings(a.Purposes)
		sort.Strings(a.Tags)
		sort.Strings(a.Links.ModelIDs)
		sort.Strings(a.Links.AgentIDs)
		sort.Strings(a.Links.PluginIDs)
	}
	sort.SliceStable(l.Assets, func(i, j int) bool {
		if l.Assets[i].Name != l.Assets[j].Name {
			return l.Assets[i].Name < l.Assets[j].Name
		}
		return l.Assets[i].ID < l.Assets[j].ID
	})
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(path(), append(b, '\n'))
}

func capHistory(h []Change) []Change {
	if len(h) <= maxHistory {
		return h
	}
	return slices.Clone(h[len(h)-maxHistory:])
}

func index(l *ledger, id string) int {
	for i := range l.Assets {
		if l.Assets[i].ID == id {
			return i
		}
	}
	return -1
}

// Read is the whole page. A file that doesn't exist is an empty ledger; one
// that doesn't parse is unknown, not empty; any other error is the disk's.
func Read() (View, error) {
	mu.Lock()
	defer mu.Unlock()
	l, unread, err := readLedger()
	if err != nil {
		return View{}, err
	}
	if unread != "" {
		return View{Assets: []Asset{}, Unread: unread}, nil
	}
	return viewOf(l), nil
}

// viewOf is the page of a ledger already read. Health is read here, with
// the ledger's lock held: the files are small and a read never writes.
func viewOf(l *ledger) View {
	v := View{Assets: l.Assets, Health: make(map[string]string, len(l.Assets))}
	if v.Assets == nil {
		v.Assets = []Asset{}
	}
	for _, a := range l.Assets {
		v.Health[a.ID] = healthOf(a.ID)
	}
	return v
}

// healthOf is the health of an asset's latest snapshot; unknown when it has
// none, or when a line of its file can't be read. One bad line doesn't
// touch another asset's health: the files are one per asset.
func healthOf(id string) string {
	snaps, bad, err := readSnapshots(id)
	if err != nil || bad || len(snaps) == 0 {
		return HealthUnknown
	}
	if h := snaps[len(snaps)-1].Health; h != "" {
		return h
	}
	return HealthUnknown
}

// readSnapshots is an asset's snapshot file, in order. bad says a line
// couldn't be read; the lines that could are still returned.
func readSnapshots(id string) (snaps []Snapshot, bad bool, err error) {
	b, err := os.ReadFile(snapshotPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	for _, line := range bytes.Split(b, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var s Snapshot
		if err := json.Unmarshal(line, &s); err != nil || !validDay(s.Day) {
			bad = true
			continue
		}
		snaps = append(snaps, s)
	}
	return snaps, bad, nil
}

// Save creates an asset (old empty) or changes the one named by old. The id
// is the resource's and can't change; every field changed is appended to
// the history, and the history a caller sends is never kept — only what
// this ledger knew before is. A ledger that doesn't parse is an error, and
// nothing is written.
func Save(old string, a Asset) (View, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return View{}, err
	}
	if old != "" && a.ID == "" {
		a.ID = old
	}
	if err := check(a); err != nil {
		return View{}, err
	}
	now := nowStamp()
	a.Schema = CurrentSchema
	a.History = nil
	if old == "" {
		if index(l, a.ID) >= 0 {
			return View{}, fmt.Errorf("asset %q is already in the ledger", a.ID)
		}
		a.CreatedAt, a.UpdatedAt = now, now
		l.Assets = append(l.Assets, a)
	} else {
		if a.ID != old {
			return View{}, fmt.Errorf("asset id %q can't change from %q: a new id is a new resource", a.ID, old)
		}
		i := index(l, old)
		if i < 0 {
			return View{}, fmt.Errorf("asset %q: not in the ledger", old)
		}
		cur := l.Assets[i]
		a.CreatedAt = cur.CreatedAt
		if a.CreatedAt == "" {
			a.CreatedAt = now
		}
		a.UpdatedAt = now
		a.History = cur.History
		for _, c := range diff(cur, a) {
			c.At, c.Why, c.By, c.Kind = now, "saved", "user", "edit"
			a.History = append(a.History, c)
		}
		a.History = capHistory(a.History)
		l.Assets[i] = a
	}
	if err := l.save(); err != nil {
		return View{}, err
	}
	return viewOf(l), nil
}

// Archive puts an asset away, or brings it back. Both are the user's: the
// history says what the status was before, and restoring is that value —
// there is no guess. An asset the user typed as archived themselves has no
// such history, and restoring it is an error rather than a silent active.
func Archive(id string, restore bool) (View, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return View{}, err
	}
	i := index(l, id)
	if i < 0 {
		return View{}, fmt.Errorf("asset %q: not in the ledger", id)
	}
	a := &l.Assets[i]
	now := nowStamp()
	if restore {
		from := ""
		for j := len(a.History) - 1; j >= 0; j-- {
			if c := a.History[j]; c.Field == "status" && c.To == archivedStatus {
				from = c.From
				break
			}
		}
		if from == "" {
			return View{}, errors.New("this asset wasn't archived by magpie, so there is no status to come back to")
		}
		if a.Status == from {
			return viewOf(l), nil
		}
		a.History = append(a.History, Change{At: now, Field: "status", From: a.Status, To: from, Why: "restored", By: "user", Kind: "archive"})
		a.Status = from
		a.UpdatedAt = now
	} else {
		if a.Status == archivedStatus {
			return viewOf(l), nil
		}
		a.History = append(a.History, Change{At: now, Field: "status", From: a.Status, To: archivedStatus, Why: "archived", By: "user", Kind: "archive"})
		a.Status = archivedStatus
		a.UpdatedAt = now
	}
	a.History = capHistory(a.History)
	if err := l.save(); err != nil {
		return View{}, err
	}
	return viewOf(l), nil
}

// Delete removes an asset from the ledger, and nothing else: the vendor's
// account and its key are the user's, and the snapshot file stays. Without
// confirm it only says what still names the asset.
func Delete(id string, confirm bool) (DeleteResult, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return DeleteResult{}, err
	}
	i := index(l, id)
	if i < 0 {
		return DeleteResult{}, fmt.Errorf("asset %q: not in the ledger", id)
	}
	refs := refsOf(l.Assets[i])
	if !confirm {
		return DeleteResult{Links: refs}, nil
	}
	l.Assets = slices.Delete(l.Assets, i, i+1)
	if err := l.save(); err != nil {
		return DeleteResult{}, err
	}
	return DeleteResult{Links: refs, Deleted: true}, nil
}

// refsOf is what the ledger says the asset is behind.
func refsOf(a Asset) []string {
	refs := []string{}
	if a.Links.ProviderID != "" {
		refs = append(refs, "provider: "+a.Links.ProviderID)
	}
	for _, m := range a.Links.ModelIDs {
		refs = append(refs, "model: "+m)
	}
	for _, ag := range a.Links.AgentIDs {
		refs = append(refs, "agent: "+ag)
	}
	for _, p := range a.Links.PluginIDs {
		refs = append(refs, "plugin: "+p)
	}
	if a.Links.MCP != "" {
		refs = append(refs, "mcp: "+a.Links.MCP)
	}
	return refs
}

// RecordSnapshot appends one snapshot for the asset named by id, or one for
// every asset that isn't archived with all. With an id, a balance or expiry
// left empty is the asset's stored one; health left empty is unknown. With
// all, each asset's stored values are used and giving any value is an
// error, so a bulk record can't put one asset's numbers on another. It
// never writes anything but the snapshot files.
func RecordSnapshot(id string, all bool, in SnapshotInput) (int, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return 0, err
	}
	if in.Balance != "" && !decimalRe.MatchString(in.Balance) {
		return 0, fmt.Errorf("balance %q: a decimal number, as 8.20", in.Balance)
	}
	if in.ExpiresAt != "" {
		if err := checkTime("expiresAt", in.ExpiresAt); err != nil {
			return 0, err
		}
	}
	if in.Health != "" && !slices.Contains(Healths, in.Health) {
		return 0, fmt.Errorf("health %q: one of %s", in.Health, strings.Join(Healths, ", "))
	}
	day := in.Day
	if day == "" {
		day = time.Now().Format(dayFormat)
	}
	if !validDay(day) {
		return 0, fmt.Errorf("day %q: as 2006-01-02", day)
	}
	switch {
	case id != "" && all:
		return 0, errors.New("record one asset's snapshot, or every asset's, not both")
	case id == "" && !all:
		return 0, errors.New("name an asset, or all for every asset")
	case all:
		if in.Balance != "" || in.ExpiresAt != "" || in.Health != "" || in.Note != "" {
			return 0, errors.New("all records each asset's own balance, expiry and health: give no values with it")
		}
	}
	byAsset := map[string][]Snapshot{}
	if all {
		for _, a := range l.Assets {
			if a.Status == archivedStatus {
				continue
			}
			byAsset[a.ID] = []Snapshot{{
				Day:       day,
				Source:    manual,
				Balance:   a.Billing.Balance,
				ExpiresAt: a.Billing.ExpiresAt,
				Health:    HealthUnknown,
			}}
		}
	} else {
		i := index(l, id)
		if i < 0 {
			return 0, fmt.Errorf("asset %q: not in the ledger", id)
		}
		a := l.Assets[i]
		s := Snapshot{Day: day, Source: manual, Health: in.Health, Note: in.Note, Balance: in.Balance, ExpiresAt: in.ExpiresAt}
		if s.Balance == "" {
			s.Balance = a.Billing.Balance
		}
		if s.ExpiresAt == "" {
			s.ExpiresAt = a.Billing.ExpiresAt
		}
		if s.Health == "" {
			s.Health = HealthUnknown
		}
		byAsset[id] = []Snapshot{s}
	}
	return appendSnapshots(byAsset)
}

// appendSnapshots writes each asset's snapshots as lines of its file, in
// the order given.
func appendSnapshots(byAsset map[string][]Snapshot) (int, error) {
	if len(byAsset) == 0 {
		return 0, nil
	}
	if err := os.MkdirAll(snapshotsDir(), 0o755); err != nil {
		return 0, err
	}
	n := 0
	for id, list := range byAsset {
		var buf bytes.Buffer
		for _, s := range list {
			b, err := json.Marshal(s)
			if err != nil {
				return n, err
			}
			buf.Write(b)
			buf.WriteByte('\n')
		}
		f, err := os.OpenFile(snapshotPath(id), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return n, err
		}
		if _, err := f.Write(buf.Bytes()); err != nil {
			f.Close()
			return n, err
		}
		if err := f.Close(); err != nil {
			return n, err
		}
		n += len(list)
	}
	return n, nil
}

// Snapshots is an asset's history by day, oldest first, for the last days
// days (30 when days isn't positive). A day recorded more than once keeps
// its last snapshot; a line that can't be read is left out, and the asset's
// health already says unknown.
func Snapshots(id string, days int) ([]Snapshot, error) {
	mu.Lock()
	defer mu.Unlock()
	if !idRe.MatchString(id) {
		return nil, fmt.Errorf("asset id %q: use lowercase letters, digits, - _ and .", id)
	}
	snaps, _, err := readSnapshots(id)
	if err != nil {
		return nil, err
	}
	if days <= 0 {
		days = defaultSnapshotDays
	}
	from := time.Now().AddDate(0, 0, -(days - 1)).Format(dayFormat)
	byDay := map[string]Snapshot{}
	for _, s := range snaps {
		if s.Day < from {
			continue
		}
		byDay[s.Day] = s
	}
	keys := make([]string, 0, len(byDay))
	for k := range byDay {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Snapshot, 0, len(keys))
	for _, k := range keys {
		out = append(out, byDay[k])
	}
	return out, nil
}

// check is what a save accepts. Enums are checked when set; kind and status
// may be empty on an asset imported in part.
func check(a Asset) error {
	if !idRe.MatchString(a.ID) {
		return fmt.Errorf("id %q: use lowercase letters, digits, - _ and .", a.ID)
	}
	if strings.TrimSpace(a.Name) == "" {
		return errors.New("name is required")
	}
	if strings.TrimSpace(a.Vendor) == "" {
		return errors.New("vendor is required")
	}
	for _, f := range []struct {
		name string
		set  []string
		v    string
	}{
		{"kind", Kinds, a.Kind},
		{"status", Statuses, a.Status},
		{"access.auth", Auths, a.Access.Auth},
		{"billing.charge", Charges, a.Billing.Charge},
		{"billing.term", Terms, a.Billing.Term},
		{"billing.unit", Units, a.Billing.Unit},
		{"billing.keepalive", Keepalives, a.Billing.Keepalive},
		{"billing.idle", Idles, a.Billing.Idle},
		{"billing.card", Cards, a.Billing.Card},
		{"billing.supply", Supplies, a.Billing.Supply},
	} {
		if err := inSet(f.name, f.set, f.v); err != nil {
			return err
		}
	}
	for _, p := range a.Access.Protocols {
		if err := inSet("access.protocols", Protocols, p); err != nil {
			return err
		}
	}
	switch a.Billing.Term {
	case "fixed":
		if a.Billing.ExpiresAt == "" {
			return errors.New("billing: term fixed needs an expiresAt")
		}
	case "balance":
		if a.Billing.BalanceUnit == "" {
			return errors.New("billing: term balance needs a balanceUnit")
		}
	}
	if a.Billing.Price != "" && !decimalRe.MatchString(a.Billing.Price) {
		return fmt.Errorf("billing.price %q: a decimal number, as 5.00", a.Billing.Price)
	}
	if a.Billing.Balance != "" && !decimalRe.MatchString(a.Billing.Balance) {
		return fmt.Errorf("billing.balance %q: a decimal number, as 8.20", a.Billing.Balance)
	}
	if err := checkTime("billing.expiresAt", a.Billing.ExpiresAt); err != nil {
		return err
	}
	if err := checkTime("access.verifiedAt", a.Access.VerifiedAt); err != nil {
		return err
	}
	if err := checkURL("access.console", a.Access.Console); err != nil {
		return err
	}
	if err := checkURL("access.api", a.Access.API); err != nil {
		return err
	}
	return nil
}

func inSet(name string, set []string, v string) error {
	if v == "" {
		return nil
	}
	if !slices.Contains(set, v) {
		return fmt.Errorf("%s %q: one of %s", name, v, strings.Join(set, ", "))
	}
	return nil
}

func checkTime(name, v string) error {
	if v == "" {
		return nil
	}
	if _, err := time.Parse(time.RFC3339, v); err != nil {
		return fmt.Errorf("%s %q: a time with its zone, as 2026-12-01T00:00:00+08:00", name, v)
	}
	return nil
}

func checkURL(name, v string) error {
	if v == "" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s %q: an http or https address", name, v)
	}
	return nil
}

// diff is the fields a save changed, for the history: every field whose
// text changed, one Change each. Lists are not tracked; the billing and the
// status are.
func diff(old, now Asset) []Change {
	var out []Change
	add := func(field, from, to string) {
		if from != to {
			out = append(out, Change{Field: field, From: from, To: to})
		}
	}
	add("name", old.Name, now.Name)
	add("kind", old.Kind, now.Kind)
	add("vendor", old.Vendor, now.Vendor)
	add("region", old.Region, now.Region)
	add("status", old.Status, now.Status)
	add("statusNote", old.StatusNote, now.StatusNote)
	add("desc", old.Desc, now.Desc)
	add("access.console", old.Access.Console, now.Access.Console)
	add("access.api", old.Access.API, now.Access.API)
	add("access.ssh", old.Access.SSH, now.Access.SSH)
	add("access.auth", old.Access.Auth, now.Access.Auth)
	add("access.keyRef", old.Access.KeyRef, now.Access.KeyRef)
	add("access.account", old.Access.Account, now.Access.Account)
	add("access.showLogin", truth(old.Access.ShowLogin), truth(now.Access.ShowLogin))
	add("access.verifiedAt", old.Access.VerifiedAt, now.Access.VerifiedAt)
	add("specs.cpu", old.Specs.CPU, now.Specs.CPU)
	add("specs.memoryGB", number(old.Specs.MemoryGB), number(now.Specs.MemoryGB))
	add("specs.diskGB", number(old.Specs.DiskGB), number(now.Specs.DiskGB))
	add("specs.gpu", old.Specs.GPU, now.Specs.GPU)
	add("specs.os", old.Specs.OS, now.Specs.OS)
	add("specs.runtime", old.Specs.Runtime, now.Specs.Runtime)
	add("specs.concurrency", strconv.Itoa(old.Specs.Concurrency), strconv.Itoa(now.Specs.Concurrency))
	add("billing.charge", old.Billing.Charge, now.Billing.Charge)
	add("billing.term", old.Billing.Term, now.Billing.Term)
	add("billing.price", old.Billing.Price, now.Billing.Price)
	add("billing.currency", old.Billing.Currency, now.Billing.Currency)
	add("billing.unit", old.Billing.Unit, now.Billing.Unit)
	add("billing.quota", old.Billing.Quota, now.Billing.Quota)
	add("billing.resetAt", old.Billing.ResetAt, now.Billing.ResetAt)
	add("billing.expiresAt", old.Billing.ExpiresAt, now.Billing.ExpiresAt)
	add("billing.balance", old.Billing.Balance, now.Billing.Balance)
	add("billing.balanceUnit", old.Billing.BalanceUnit, now.Billing.BalanceUnit)
	add("billing.keepalive", old.Billing.Keepalive, now.Billing.Keepalive)
	add("billing.idle", old.Billing.Idle, now.Billing.Idle)
	add("billing.card", old.Billing.Card, now.Billing.Card)
	add("billing.supply", old.Billing.Supply, now.Billing.Supply)
	add("billing.note", old.Billing.Note, now.Billing.Note)
	add("local", truth(old.Local), truth(now.Local))
	return out
}

func truth(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func number(f float64) string {
	if f == 0 {
		return ""
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func nowStamp() string { return time.Now().Format(time.RFC3339) }

func validDay(s string) bool {
	_, err := time.Parse(dayFormat, s)
	return err == nil
}
