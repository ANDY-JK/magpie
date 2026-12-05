package usageapi

import (
	"fmt"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// rankBenchLog is the log a ranking benchmark ranks: ten days of the
// review's busy day, 2,000 calls a day over eight providers, and those
// providers set up so their names and models are read as they are.
func rankBenchLog(b *testing.B) (time.Time, []provider.Provider) {
	b.Helper()
	home := b.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "APPDATA", "LOCALAPPDATA"} {
		b.Setenv(key, home)
	}
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.Local)
	oldClock := usage.Clock
	usage.Clock = func() time.Time { return now }
	b.Cleanup(func() { usage.Clock = oldClock })
	oldLogs := usage.LogCalls
	usage.LogCalls = nil
	b.Cleanup(func() { usage.LogCalls = oldLogs })
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("p%d", i)
		p := provider.Provider{ID: id, Name: id, Key: "k-" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{fmt.Sprintf("m%d", i%4)}}
		if err := provider.Save(p); err != nil {
			b.Fatal(err)
		}
	}
	for day := 0; day < 10; day++ {
		for i := 0; i < 2000; i++ {
			usage.Append(usage.Record{
				Time:     now.Add(-time.Duration(day)*24*time.Hour - time.Duration(i)*time.Second),
				Agent:    "codex",
				Provider: fmt.Sprintf("p%d", i%8),
				Model:    fmt.Sprintf("m%d", i%4),
				Input:    100,
				Output:   50,
				Status:   200,
			})
		}
	}
	return now, provider.All()
}

// BenchmarkRankCacheHit is the ranking tab's 5-second ask over an
// unchanged log: the period is already ranked, so what is timed is the
// cache's own check and copy, not the period's rows (P1-8, perf-1).
func BenchmarkRankCacheHit(b *testing.B) {
	_, all := rankBenchLog(b)
	Rank(usage.All, all, time.Local) // the page's first read, kept
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Rank(usage.All, all, time.Local)
	}
}

// BenchmarkRankBuild is the same period ranked afresh each ask: the rows
// rebuilt, the shares and the details counted, which a cached ask spares.
func BenchmarkRankBuild(b *testing.B) {
	now, all := rankBenchLog(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rankNow(usage.All, all, time.Local, now, 0)
	}
}
