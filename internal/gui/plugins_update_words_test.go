package gui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An update waits for the reader's click: an npm or git release carries no
// signature, so magpie installs none by itself (docs/subsystems/
// plugin-runtime.md, "Updates wait for the reader"; internal/plugin's
// CheckUpdates writes every newer version to waiting). The Plugins page's
// Update button must say that, not that magpie updates the plugin within
// the hour: that line was true only while the community's plugins installed
// by themselves (安全修复-2026-12-05 §4).
func TestPluginsPageSaysAnUpdateWaitsForTheReader(t *testing.T) {
	js, err := os.ReadFile("assets/plugins.js")
	if err != nil {
		t.Fatal(err)
	}
	page := string(js)
	const old = "magpie updates it by itself within the hour; Update does it now"
	const key = "A newer version is ready; click Update to install it"
	if strings.Contains(page, old) {
		t.Errorf("plugins.js still says %q: an update waits for the reader now", old)
	}
	// the line that says it is the community's, unpinned: no other plugin's
	// Update button carries the sentence
	var said string
	for _, line := range strings.Split(page, "\n") {
		if strings.Contains(line, `t("`+key+`")`) {
			said = line
			break
		}
	}
	if said == "" {
		t.Fatalf("plugins.js's Update button no longer says %q", key)
	}
	for _, guard := range []string{`pkg.startsWith("@magpie-community/")`, `!/@(?!latest$)[^@/]+$/`} {
		if !strings.Contains(said, guard) {
			t.Errorf("the sentence is not kept to the unpinned community's plugins (%s): %s", guard, said)
		}
	}
	// English is the key itself; the window says it in each of the others,
	// with a translation that is not empty and the old key gone.
	re := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `":\s*"([^"]*)"`)
	for _, lang := range []string{"zh", "zh-TW", "ja", "de"} {
		b, err := os.ReadFile(filepath.Join("assets", "i18n."+lang+".js"))
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		if strings.Contains(src, `"`+old+`"`) {
			t.Errorf("i18n.%s.js still has the old key", lang)
		}
		m := re.FindStringSubmatch(src)
		if m == nil {
			t.Errorf("i18n.%s.js says no %q", lang, key)
		} else if strings.TrimSpace(m[1]) == "" {
			t.Errorf("i18n.%s.js translates %q to nothing", lang, key)
		}
	}
}
