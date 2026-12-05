package gui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// One test request carries every model, and each model still gets its own
// time: a slow first four use up their own minutes, not those of the
// models queued behind them, which a batch's single clock left "not
// asked: context deadline exceeded" where each model's own request had its
// whole time.
func TestProviderTestBatchGivesEachModelItsOwnTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	old := testOneMost
	testOneMost = 60 * time.Millisecond
	t.Cleanup(func() { testOneMost = old })

	var mu sync.Mutex
	asks := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			// the provider's list, which a save or a test may read
			_, _ = io.WriteString(w, `{"data":[{"id":"m0"}]}`)
			return
		}
		_, _ = io.ReadAll(r.Body)
		mu.Lock()
		asks++
		mu.Unlock()
		// slower than one model's own time: the models behind it must not
		// lose theirs waiting
		time.Sleep(90 * time.Millisecond)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"hi"}}]}`)
	}))
	defer up.Close()
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(action, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/"+action, strings.NewReader(body)))
		return w
	}
	models := make([]string, 8)
	for i := range models {
		models[i] = fmt.Sprintf("m%d", i)
	}
	quoted := `"` + strings.Join(models, `","`) + `"`
	if w := post("save", `{"id":"relay","name":"Relay","key":"sk-x","chat":"`+up.URL+`/v1","models":[`+quoted+`],"new":true}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	w := post("test", `{"id":"relay","test":[`+quoted+`]}`)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got struct{ Results []provider.Result }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Results) != len(models) {
		t.Fatalf("%d results for %d models: %+v", len(got.Results), len(models), got.Results)
	}
	for _, r := range got.Results {
		if strings.Contains(r.Error, "not asked") {
			t.Fatalf("%s was never asked: %s", r.Model, r.Error)
		}
	}
	mu.Lock()
	n := asks
	mu.Unlock()
	if n != len(models) {
		t.Fatalf("upstream was asked %d times, want each of the %d models asked", n, len(models))
	}
}
