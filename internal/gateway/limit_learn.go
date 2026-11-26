package gateway

import (
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// saidLimitRe reads the window a vendor names when it turns a request away
// over its size: "This model's maximum context length is 8192 tokens",
// "maximum context length is 65536", "context window is 128000 tokens".
// Only a number the vendor said is kept, and only as the limit of the model
// that was asked.
var saidLimitRe = regexp.MustCompile(`(?i)(?:(?:maximum|max|available|configured)\s+)?(?:context|prompt|input)\s*(?:window|length|size|tokens?)?\s*(?:is|:|=)?\s*([\d,]+)`)

// saidLimitTokens is the window the vendor named in body, or 0.
func saidLimitTokens(body string) int {
	m := saidLimitRe.FindStringSubmatch(body)
	if len(m) < 2 {
		return 0
	}
	n, err := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// noteSaidLimit keeps a window a vendor said under its model, if it is
// lower than what magpie believed: a relay that advertises 1M but refuses
// past 128K is then routed and compacted at 128K from the next request on.
// A larger number is left alone — one refusal at a small prompt says
// nothing about the top of the window — and nothing is written but on a
// 400/413/422 whose words say the request was too long. Only this
// computer's relays (custom providers) are corrected; a preset's or a
// subscription's model keeps what its vendor and the catalog say.
func noteSaidLimit(c candidate, status int, body []byte) {
	if c.model == "" || (status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge && status != http.StatusUnprocessableEntity) || !tooLong(status, string(wordsOf(body))) {
		return
	}
	p := c.p
	if p.IsPlugin() || p.Account != nil || p.Preset != "" || p.Off {
		return
	}
	n := saidLimitTokens(string(wordsOf(body)))
	if n <= 0 {
		return
	}
	known := p.ContextOf(c.model)
	for _, e := range provider.Served() {
		if e.Provider.ID == p.ID && (e.Model == c.model || e.ID == c.model || e.ID == p.ID+"/"+c.model) && e.Context > 0 {
			if known == 0 || e.Context < known {
				known = e.Context
			}
			break
		}
	}
	if known > 0 && n >= known {
		return
	}
	q, err := provider.Find(p.ID)
	if err != nil {
		return
	}
	// only write when the *stored* override is missing or above the number
	// the vendor said: a catalog guess that is lower is the gate above,
	// while ContextOf folds that guess in and would block the write
	if had := q.Contexts[c.model]; had > 0 && had <= n {
		return
	}
	if q.Contexts == nil {
		q.Contexts = map[string]int{}
	}
	q.Contexts[c.model] = n
	if err := provider.Save(*q); err != nil {
		return
	}
	log.Printf("cap probe: %s/%s said its context is %d; saved as its window", p.ID, c.model, n)
}
