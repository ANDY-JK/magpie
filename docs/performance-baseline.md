# Performance baseline (P1-5, 2026-12-03)

Scope: add measurement only. No request-processing path is changed. The
benchmark fixtures and their semantics are unchanged except that
`BenchmarkGroupLooksHeld` and `BenchmarkHistoryLook` now also report
allocs/op, and `BenchmarkFoldTalliesBoth` is new.

## Environment

Windows 10.0.26300 x64, 16 threads. Check with `go version` and `go env
GOOS GOARCH`; values differ on other machines, so none of the numbers are
regression thresholds.

## What to measure

- `BenchmarkGroupLooksHeld` (`internal/provider/group_held_test.go:290`):
  the group look-ups one request to a group makes under its Hold.
- `BenchmarkHistoryLook` (`internal/gateway/history_test.go:532`): the
  Routing view's look with no day, every 15s, at a busy day's file (20k
  routes × 40 weighed).
- `BenchmarkFoldTalliesBoth` (`internal/gateway/history_test.go`): the same
  20k-line file folded once into tallies and once into availability. Each
  iteration starts with fresh maps, so every pass measures the same work.
  This isolates the double unmarshal in `foldTalliesBoth`
  (`internal/gateway/history.go:791`): `foldTally` (`:822`) and
  `foldAvailability` (`:667`) each unmarshal the same line, and `tallyKey`
  (`:636`) marshals a key for accounts. It is measured, not changed.
- `BenchmarkGroupOverhead` / `BenchmarkGroupOverheadParallel`
  (`internal/gateway/group_overhead_bench_test.go`): the full run is slow.
  `-bench` is a prefix match, so `BenchmarkGroupOverhead` also runs
  `BenchmarkGroupOverheadParallel`; record which benchmarks actually ran.

Existing dated figures at the top of `group_overhead_bench_test.go`
(2026-11-18) are from the prior audit; `BenchmarkGroupEntries`
1048963100 ns/op and `BenchmarkGroupLooksHeld` 7010650 ns/op are also
audit-provided, not re-measured here. Treat all of them as historical
context, not verification of this change.

## Commands (run by the implementer, not by review)

```
go test ./internal/provider -run '^$' -bench 'BenchmarkGroupLooksHeld' -benchtime=10x -count=1
go test ./internal/gateway -run '^$' -bench 'BenchmarkFoldTalliesBoth|BenchmarkHistoryLook' -benchtime=3x -count=1
go test ./internal/gateway -run '^$' -bench 'BenchmarkGroupOverhead' -benchtime=1x -count=1
```

Use a timeout long enough for the last command; if it times out, run a
subset and state exactly which names ran. Do not write down a number that
was not produced by an actual run. Results from the implementation run (2026-12-03, Windows 10.0.26300 x64,
16 threads, `cpu: 13th Gen Intel(R) Core(TM) i5-13400`, Go as installed on
that machine):

| Benchmark | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| BenchmarkGroupLooksHeld-16 | 721920 | 1630479 | 1541 |
| BenchmarkHistoryLook-16 | 119967 | 23485 | 19 |
| BenchmarkFoldTalliesBoth-16 | 1843517967 | 2133906672 | 1343908 |
| BenchmarkGroupOverhead (200KB, stream=false, catalog=12x20), p0/m1 | 19369400 | 5273040 | 14869 |
| BenchmarkGroupOverhead (200KB, stream=false, catalog=12x20), group/g1 | 559964800 | 5538528 | 16050 |
| BenchmarkGroupOverhead (200KB, stream=false, catalog=12x20), group/g4 | 19874500 | 5826552 | 16225 |
| BenchmarkGroupOverheadParallel (200KB, stream=false, catalog=12x20), p0/m1 | 34585600 | not reported | not reported |
| BenchmarkGroupOverheadParallel (200KB, stream=false, catalog=12x20), group/g4 | 45125400 | not reported | not reported |

The first two rows are from the exact commands above with `-benchtime=10x`
and `-benchtime=3x`. The `BenchmarkFoldTalliesBoth` row is roughly 1.84s/op
and 1.34M allocs/op for 20k routes × 40 weighed tries — the double parse on
the measured path, not a regression threshold. The full group-overhead
command (`-benchtime=1x`) ran 75 sub-benchmarks in 1425.334s and PASSed;
because `-bench` is a prefix match, it ran both `BenchmarkGroupOverhead`
(54 cases, with B/op and allocs/op) and `BenchmarkGroupOverheadParallel`
(21 cases, no B/op or allocs/op printed). The two of each are representative
rows from that run, not a complete copy of the log. No cpu-ms/op column is
shown in the small table above; cpu-ms/op values were printed for the
non-parallel cases. These are one-shot measurements on a loaded machine,
not regression thresholds.

Verification in this pass: `gofmt -l` on the three changed Go files printed
nothing. The three benchmark commands above all exited 0 (`PASS`). Focused
`go test ./internal/gateway -run '^TestHistory|^TestFold|^TestDayTallies'
-count=1` passed. A full `go test ./internal/provider ./internal/gateway
-count=1` hit the default 10m per-package timeout, and a later provider-only
run failed `TestPluginCheckinRunsAsTheBuiltinsDo` even alone; that test is in
an unmodified file, so the failure is pre-existing and unrelated to these
test-only changes. Full-suite green is not asserted here.

## Live signals already exposed (no code change)

- `Busy{requests, tools, last}` in `internal/gateway/busy.go:26-46`.
- `Server.Active()` in `internal/gateway/active.go:164-192`: id, agent,
  session, millis, phase, route, model, provider.
- `ProcessStats` in `internal/gateway/process_stats.go:137-170`: heap
  fields, NumGC, Goroutines, CPU, NumCPU, UsageDrops,
  Substitutions24h, Refusals24h; sampled every 15s, 960 points (~4h) in
  `process_stats.go:20-28,35-42,71`.
- History tallies and availability are folded from the same `.jsonl`
  (`internal/gateway/history.go:791-813`).
- Read-only endpoints: `GET /api/busy` (`internal/gui/providers.go:1346-1353`,
  calls `gw.Busy()` and `gw.Active()`); `GET /api/process?history=1`
  (`internal/gui/providers.go:1362-1371`, calls `ProcessNow()` and
  `ProcessHistory()`). No Go test exists for these endpoints in
  `internal/gui`; they are only used to capture a baseline, not modified.

## Follow-up candidate

`foldTalliesBoth`'s double parse is the next thing to consider changing,
once the baseline above is recorded. This pass only measures it.
