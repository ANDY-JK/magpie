# Assets: the ledger of servers, keys and credits

The Assets page, the Library's **Servers** tab, keeps the user's own ledger of
the servers, keys and credits they pay for: what each one is, what it costs,
when it runs out, and what in magpie it is behind. It is a ledger and nothing
more. Nothing in it reaches a vendor, probes an address, wakes a machine or
schedules a check: a balance, an expiry and a snapshot's health are what the
user typed. It keeps no secret either — an asset names where its key lives
(`Access.KeyRef`), never the key — and it shares nothing with
[the library](library.md): a snapshot must never rewrite an agent's files, so
the library's lock, `change` and `sync` are never taken here.

## Responsibilities and sources of truth

| Part | Responsibility | Source |
| --- | --- | --- |
| The ledger | `Asset` is one row: `Schema`, `ID` (stable — a new id is a new resource), `Name`, `Kind`, `Vendor`, `Region`, `Status`, `StatusNote`, `Desc`, `Access`, `Specs`, `Billing`, `Purposes`, `Links`, `Tags`, `Local`, `CreatedAt`, `UpdatedAt` and the append-only `History`. `Access` holds the console/API/SSH addresses, the protocols, the authentication method and `KeyRef`; `Specs` the CPU, GPU, memory, disk, OS, runtime, models and concurrency; `Billing` what money leaves for it (charge, term, price, currency, unit, quota, reset, expiry, balance, keepalive, idle, card, supply, note). `Links` lists the provider, model, agent, plugin and MCP names the asset is behind, for display only. `Local` is stored and versioned
but nothing acts on it yet, since no sync carries the ledger. The whole file
is read and written by [`assets.go`](../../internal/assets/assets.go) (`Asset`
at line 107). | [`assets.go`](../../internal/assets/assets.go) |
| Where it lives | `settings.Dir()/assets.json` (`path`, `assets.go:255`; `settings.Dir` is the portable data folder, else `~/.config/magpie`, [`settings.go`](../../internal/settings/settings.go) line 1662). It is written with `json.MarshalIndent` and a newline through `edit.WriteAtomic`, assets sorted by name then id and every list inside them sorted, so a save that changed one field changes one line. | [`assets.go`](../../internal/assets/assets.go) (`save`, line 300) |
| Snapshots | One JSON line per snapshot, appended to `settings.Dir()/assets-snapshots/<id>.jsonl` (`snapshotPath`). A `Snapshot` is `Day` (`2006-01-02`), `Source` (always `manual` in v1), `Balance`, `ExpiresAt`, `Health` and `Note`. | [`assets.go`](../../internal/assets/assets.go) (`Snapshot` line 202, `appendSnapshots` line 641) |
| Enumerations | `Kinds`, `Statuses`, `Auths`, `Protocols`, `Charges`, `Terms`, `Units`, `Keepalives`, `Idles`, `Cards`, `Supplies` and `Healths` are the accepted values; the page's menus use these for the axes they offer (`ASSET_ENUM` in the library plugin's `client.js`: kind, status, authentication, charge, term, unit, keepalive and health). `HealthUnknown` is `unknown`. | [`assets.go`](../../internal/assets/assets.go) (line 58) |
| What the page gets | `Read` answers a `View`: the assets, each one's latest snapshot health (`Health`, by id) and `Unread`, which is empty unless the file couldn't be understood. | [`assets.go`](../../internal/assets/assets.go) (`View` line 229, `Read` line 348) |
| The routes | `assetsRoutes` serves `GET /api/assets`, `POST /api/assets/save`, `POST /api/assets/archive`, `POST /api/assets/delete`, `POST /api/assets/snapshot` and `GET /api/assets/snapshots?id=&days=`, registered in `Handler` right after the library's routes. | [`assets.go`](../../internal/gui/assets.go), [`api.go`](../../internal/gui/api.go) (`assetsRoutes` line 16, registered at line 1370) |

The ledger is not part of any backup, WebDAV/S3 sync or profile bundle:
`assets.json` is named nowhere outside `internal/assets` and
`internal/gui/assets.go`, so a carried library neither takes it to another
computer nor takes that computer's away (deferred, below).

## Runtime paths

1. **Read.** Opening the Servers tab (`openTab`) or finding no ledger yet calls
   `loadAssets`, which reads `GET /api/assets`; an answer older than one
   already taken is dropped (`assetsTaken`). `Read` takes the package mutex,
   reads the file, then reads each asset's snapshot file for its health.
2. **Edit.** The editor posts `POST /api/assets/save` with `old` (the id being
   changed, empty for a new asset) and the whole `asset`; `Save` loads the
   ledger strictly, checks the asset, diffs it against what the ledger had, and
   writes. The route answers the whole `View`, so the page redraws from the
   store rather than from what it sent.
3. **Archive and restore.** `POST /api/assets/archive` with `id` and `restore`.
   Archiving appends `Change{Field: "status", From: <status>, To: "archived"}`
   and sets the status; restoring takes the `From` of the newest such change.
   An asset already in that state is a no-op.
4. **Snapshot.** `POST /api/assets/snapshot` appends one line to one asset's
   file, or one to each non-archived asset's with `all: true`, and answers the
   `View` with `recorded`, the number of lines written. `GET
   /api/assets/snapshots?id=&days=` answers one asset's snapshots by day for
   the last `days` days (30 when absent or not positive), oldest first.
5. **Delete.** `POST /api/assets/delete` with `id` alone answers
   `{links, deleted: false}` and removes nothing; with `id` and `confirm: true`
   it removes the ledger row and answers `deleted: true`. The snapshot file and
   the vendor's account are never touched.
6. **Draw.** Every write answers the whole `View` (or, for delete, the
   `DeleteResult`), and the page keeps it as the new ledger and redraws.

## State, validation and failure behavior

- **A file that can't be understood is unknown, not empty.** A missing
  `assets.json` is an empty ledger. One that doesn't parse, or whose `schema`
  is newer than `CurrentSchema` (1), comes back as `View{Unread: "<path>: …"}`
  with no assets, and the route still answers 200: the page says the ledger is
  unknown and names why, rather than showing an empty one. A save on such a
  file is refused (400) and the bytes are left exactly as they were, so nothing
  is ever written back over what wasn't read (`readLedger`, `load`, `Read`,
  `TestReadIsUnknownNotEmpty`).
- **A save validates before it writes** (`check`): the id is lowercase
  letters, digits, `.`, `_` and `-` (at most 64, starting with a letter or
  digit); `name` and `vendor` are required; each enum is checked when set;
  `billing.term` `fixed` needs an `expiresAt` and `balance` needs a
  `balanceUnit`; `price` and `balance` are decimal strings, never floats;
  `billing.expiresAt` and `access.verifiedAt` are RFC 3339 times with a zone;
  `access.console` and `access.api` are http(s) URLs. `kind` and `status` may
  be empty on a save (an asset imported in part), which is narrower than the
  prototype's required column. `billing.resetAt` is free text (a phrase like
  "每月 1 日" is allowed).
- **The id is the resource.** A save that changes it is refused, as is a new
  asset whose id the ledger already has. `createdAt` is kept from the ledger
  and `updatedAt` set on every save; the history a caller sends is discarded,
  so only what this ledger knew before is versioned.
- **History is append-only.** Each changed scalar field appends one `Change`
  (field, from, to, `at`, `why`, `by`, `kind`), newest last, capped at
  `maxHistory` (100) — older ones fall off the front. Lists (tags, purposes,
  links, protocols, models) are not versioned. `TestSaveAppendsHistory`,
  `TestHistoryKeepsTheLastHundred`.
- **Restore has no guess.** It comes back to the status the archive change
  recorded. An asset the user typed as `archived` themselves has no such
  change, and restoring it is an error (400) rather than a silent `active`
  (`TestArchiveRestore`).
- **A snapshot never invents a value.** With an id, a `balance` or `expiresAt`
  left empty is the asset's stored one and `health` left empty is `unknown`.
  With `all: true`, every non-archived asset is recorded with its own stored
  balance and expiry and `unknown` health, and giving any value with it is an
  error, so a bulk record can't put one asset's numbers on another. Naming
  neither an id nor `all` is an error, and so is both. The day defaults to
  today and is `2006-01-02`. A bad balance, a time without a zone, an unknown
  health or a bad day is refused before anything is written
  (`TestSnapshotDefaults`, `TestSnapshotAllUsesEachAssetsOwnValues`,
  `TestSnapshotInputIsChecked`).
- **Health is what the user saw, not a reachability test.** The page says so
  in the snapshot form and beside the row's health, and the keepalive badge
  says it is metadatum only: nothing pings or signs in. A snapshot file with a
  line that can't be read makes only that asset `unknown`; the other assets'
  health is untouched (`TestBadSnapshotLineMarksOnlyThatAsset`).
- **Snapshots touch nothing else.** A hundred snapshots leave every file
  outside `settings.Dir()` the same size and time, leave `assets.json`'s bytes
  as they were and an agent's `settings.json` untouched
  (`TestSnapshotsLeaveOtherFilesAlone` walks the home), because the package
  imports neither the library nor anything that writes an agent's files.
- **A day recorded twice keeps its last line**, and a window is by calendar
  day (`TestSnapshotsWindowAndDays`).
- **No secret is kept.** The saved JSON has no key, token, password or secret
  field at any depth; a key is only ever named by `Access.KeyRef`
  (`TestSavedLedgerHasNoSecretField`).
- **One plain mutex.** Every read and write takes one package-level
  `sync.Mutex`, and the comment says why it is not a counting lock: nothing in
  the package calls back into itself, so there is no `sync` to re-enter. No
  work that can block runs under it.
- **The library is never entered.** No route or store function calls
  `library.change`, whose lock rewrites the agents' files, so a snapshot can
  never rewrite an agent's instructions.

## The page

The Servers tab is the sixth of the Library's eight tabs, between Subagents
and RTK (`client.js`), and its count is the assets that aren't archived. The
ledger is read when the tab is first opened and again each time it is opened,
so the count appears after the first read and not before. The tab still sits
behind the page's "no agents to write to" early return, so a user with no
installed agent sees the library's empty state rather than the ledger (v1).

The list shows, per asset, a status dot (colour by status, never a coloured
left bar), the name, `vendor · kind`, a billing line (price and unit, or the
charge; the term; balance; expiry), a keepalive badge when it isn't `none`, and
the latest snapshot's health. A click opens an inline three-column summary
(billing profile, access and key, specifications) with Edit, Details, Record a
snapshot and Archive/Restore. Archived assets are hidden until **Show archived**
is on; above six assets a filter narrows by name, vendor, kind, status, region,
description and tags.

The editor collects the fields with the app's own menus (`openProtoMenu`),
never a `<select>`; the id is made from the name for a new asset. It sets the
name, vendor, region, description, status note, kind, status, authentication,
key reference, account, sign-in switch, charge, term, price, currency, expiry,
balance and its unit, keepalive, billing note and the specs; the other enums
(protocols, idle, card, supply), the console/API/SSH addresses, `verifiedAt`,
purposes, tags, links and `local` are in the model and shown by Details when a
file has them, but no field of this editor writes them. Details is
read-only: billing, access and key (the key reference, the masked account),
specifications, usage links, the last 30 days of snapshots, the last eight
changes, and the danger zone with Archive/Restore and Delete record. Delete
first asks the route for the links and names them in its confirmation, then
sends `confirm: true`; Cancel sends nothing more. Save, archive and snapshot go
through the page's own `assetChange`, which shares only the busy flag and the
disabled buttons with the library's `change` — it never posts to
`/api/library`. Delete calls its route directly, since it reads the links
before it asks.

## Deferred

These are not in the shipped slice; the page and the store do not do them:

- **Outbound probing.** There is no `POST /api/assets/probe`; nothing reaches a
  vendor or an address. The prototype's probe flow and its domain-guessed
  billing profile are not implemented.
- **Automatic keepalive.** The page has no keepalive switch, timer, ping or
  sign-in reminder; `Billing.Keepalive` is a label.
- **A scheduler.** No daily snapshot, threshold check or background loop: a
  snapshot is only what the user records.
- **Vendor balances and usage.** No balance or spend is read from a vendor, and
  no 429/402 feeds back into routing or fallback.
- **Drift between a snapshot and the status.** Details shows the manual history
  only; it doesn't compare the two or offer to adopt one.
- **Impact checks.** `Links` is displayed and echoed by delete; it is not
  checked against `providers.json`, models or agents, and there is no
  `GET /api/assets/impact`.
- **Import, export and sync.** Nothing imports from `providers.json`, exports a
  redacted JSON, or carries `assets.json` in a backup, WebDAV/S3 sync or
  profile bundle. Because of that, the requirement that a snapshot leave the
  backup bundle alone holds vacuously today.
- **Structured billing versions.** A price change is a `Change` line; there is
  no `billingVersions` list with `effectiveAt`.

## Verification

```sh
go test ./internal/assets/ -count=1
go test ./internal/gui/ -run 'TestAssets' -count=1
node --test internal/gui/tests/library-assets.test.cjs
```

The store's tests are in
[`assets_test.go`](../../internal/assets/assets_test.go) (`TestSaveValidatesAnAsset`,
`TestReadIsUnknownNotEmpty`, `TestSnapshotDefaults`,
`TestSnapshotAllUsesEachAssetsOwnValues`, `TestSnapshotInputIsChecked`,
`TestSnapshotsWindowAndDays`, `TestBadSnapshotLineMarksOnlyThatAsset`,
`TestSnapshotsLeaveOtherFilesAlone`, `TestSaveAppendsHistory`,
`TestHistoryKeepsTheLastHundred`, `TestDeleteListsLinksFirst`,
`TestArchiveRestore`, `TestSaveKeepsTheIDAndCreatedAt`,
`TestSaveSortsByName`, `TestSavedLedgerHasNoSecretField`); the routes' in
[`assets_routes_test.go`](../../internal/gui/assets_routes_test.go)
(`TestAssetsSaveAndRead`, `TestAssetsArchiveRestore`, `TestAssetsDelete`,
`TestAssetsSnapshot`, `TestAssetsUnread`); the page's in
[`library-assets.test.cjs`](../../internal/gui/tests/library-assets.test.cjs)
(Chromium and WebKit, five languages, 440 and 1100 wide, against a fake
`/api/assets`). The package's `TestMain` runs in a home of its own
(`testenv`), never the user's real files.
