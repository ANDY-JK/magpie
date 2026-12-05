package gui

import (
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// modelStatJSON is one model at one provider in a period: every request it
// took, how many the agent got an error for, and how fast it answered the
// ones that were timed. The ranking's score and grade are beside them when
// the period held enough of the model's calls to rank it (RankMinCalls); a
// model with fewer still says its calls and errors, which is what the
// Doctor's model page needs. Parts are the score's own, Causes the kinds of
// its failures.
type modelStatJSON struct {
	Calls  int     `json:"calls"`
	Errors int     `json:"errors"`
	Timed  int     `json:"timed"`
	TTFT   int64   `json:"ttft"` // mean ms to the first token
	TPS    float64 `json:"tps"`  // output tokens a second after it

	Score  *int                 `json:"score,omitempty"`
	Grade  string               `json:"grade,omitempty"`
	Parts  []usageapi.RankPart  `json:"parts,omitempty"`
	Causes []usageapi.RankCause `json:"causes,omitempty"`
}

// periodModelStats is every model with a call in p, by catalog ref
// ("provider/model"): the period's real requests, its failures and the speed
// of its timed replies, from the same summary the Usage page reads. A model
// whose calls went to more than one host is summed under its ref, as the
// ranking sums it. The ranking's score, grade, parts and causes are merged in
// where the ranking has the model; a model under RankMinCalls has none, and
// still says its calls rather than vanishing from the page.
func periodModelStats(p usage.Period, zone *time.Location) map[string]modelStatJSON {
	out := map[string]modelStatJSON{}
	shares := map[string][]usage.Share{}
	for _, g := range usage.SummarizeTopIn(p, 0, zone).Models {
		if g.Provider == "" || g.Model == "" || g.Calls == 0 {
			continue
		}
		key := usage.ModelAtKey(g.Provider, g.Model)
		shares[key] = append(shares[key], usage.Share{ID: key, Totals: g.Totals})
	}
	for key, ss := range shares {
		t := usage.MergedTotals(ss)
		s := modelStatJSON{Calls: t.Calls, Errors: t.Errors, Timed: t.Timed}
		if t.Timed > 0 {
			s.TTFT, s.TPS = t.MeanTTFT(), t.Speed()
		}
		out[key] = s
	}
	for _, e := range usageapi.Rank(p, provider.All(), zone).Providers {
		for _, m := range e.Models {
			key := usage.ModelAtKey(e.ID, m.Model)
			s, ok := out[key]
			if !ok { // the ranking's models are the summary's, ranked
				continue
			}
			score := m.Score
			s.Score, s.Grade, s.Parts, s.Causes = &score, m.Grade, m.Parts, m.Causes
			out[key] = s
		}
	}
	return out
}

// modelStatsAPI is the Doctor's model page: every model's calls, failures
// and speed in the period it names (?period=, as the Usage page's), with the
// ranking's score beside them where the period held enough calls to rank it.
// Unlike /api/usage/rank, a model under RankMinCalls is still listed.
func modelStatsAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/model-stats", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, periodModelStats(periodOf(r.URL.Query().Get("period")), usageapi.ZoneOf(r)))
	})
}
