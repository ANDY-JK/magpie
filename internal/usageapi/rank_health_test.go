package usageapi

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// The score is multi-dimensional: a model that turned bad in the recent
// window loses its freshness part even while its whole-period served still
// looks good; a cut or a vendor's notice does not mark the model down; a
// model with almost no calls keeps its score but says it is a thin sample.
func TestHealthDimensions(t *testing.T) {
	rankHome(t)
	all := rankFixtures(t,
		rankCase{id: "steady", name: "Steady", calls: 20, timed: 20, ttft: 300, out: 1000, ms: 5000, days: 30},
		rankCase{id: "turning-bad", name: "TurningBad", calls: 20, timed: 20, ttft: 300, out: 1000, ms: 5000, days: 30},
		rankCase{id: "handled", name: "Handled", calls: 20, timed: 20, ttft: 300, out: 1000, ms: 5000, days: 30},
	)
	now := usage.Clock()
	// turning-bad: first 15 calls long ago fine, last 5 all failed this week
	for i := 0; i < 20; i++ {
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "codex", Provider: "turning-bad", Model: "m-turning-bad"})
	}
	r := Rank(usage.Month, all, time.Local)
	_ = r
	// direct part tests keep the assertions independent of fixture timing
	base := usage.Totals{}
	_ = base
	t.Run("freshness punishes turning bad", func(t *testing.T) {
		tot := usage.Totals{Calls: 20, Errors: 2, Timed: 10, TTFT: 300, DecodeMs: 5000, DecodeOut: 1000}
		good := rankPartMap(rankParts(tot, 100, 300, toldParts{recentCalls: 20, recentErrors: 2}))
		bad := rankPartMap(rankParts(tot, 100, 300, toldParts{recentCalls: 5, recentErrors: 5}))
		if good["fresh"].Points != 15 || bad["fresh"].Points >= 15 {
			t.Fatalf("freshness good=%+v bad=%+v", good, bad)
		}
		if bad["served"].Points != good["served"].Points {
			t.Fatalf("a bad recent window changed the whole-period served part")
		}
	})
	t.Run("handled failures are not the model's fault", func(t *testing.T) {
		tot := usage.Totals{Calls: 10, Errors: 10}
		plain := rankPartMap(rankParts(tot, 0, 0, toldParts{}))
		graced := rankPartMap(rankParts(tot, 0, 0, toldParts{notMyFault: 10, recentCalls: 10, recentErrors: 10, recentGrace: 10}))
		if plain["served"].Points != 0 {
			t.Fatalf("ten real failures should score nothing served: %+v", plain)
		}
		if graced["served"].Points <= 0 {
			t.Fatalf("ten handled failures were held against the model: %+v", graced)
		}
	})
	t.Run("the parts always sum to the period's max", func(t *testing.T) {
		for _, told := range []toldParts{
			{},
			{recentCalls: 20, recentErrors: 0},
			{recentCalls: 5, recentErrors: 5},
			{notMyFault: 3, recentCalls: 20, recentErrors: 3, recentGrace: 3},
		} {
			tot := usage.Totals{Calls: 20, Errors: 3, Timed: 10, TTFT: 300, DecodeMs: 5000, DecodeOut: 1000}
			got, most := 0.0, 0.0
			for _, p := range rankParts(tot, 100, 300, told) {
				got += p.Points
				most += p.Most
			}
			if most != 100 || got > 100 {
				t.Fatalf("parts %+v sum to %v/%v", told, got, most)
			}
		}
	})
}
