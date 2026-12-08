package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// refusalSource is a plugin serving zed whose provider.models hook refuses
// its list the way a vendor does when the account has no plan, and writes a
// line every time it is asked.
func refusalSource() string {
	return `import fs from "node:fs"

const ID = "zed"
const log = () => {
  const p = process.env.MODELS_REFUSAL_LOG
  if (p) fs.appendFileSync(p, "asked\n")
}

export const Refusing = async () => ({
  config: async (cfg) => {
    cfg.provider = cfg.provider ?? {}
    cfg.provider[ID] = { name: "Zed", npm: "@ai-sdk/openai-compatible", api: "https://zed.invalid", models: { "zed-1": { name: "Zed One" } } }
  },
  auth: { provider: ID, methods: [{ type: "api", label: "API key" }] },
  provider: {
    id: ID,
    async models() {
      log()
      throw new Error("Zed: User does not have an active subscription. (402)")
    },
  },
})
`
}

// A models hook that refused its list for good (no subscription, a revoked
// sign-in, a key the vendor doesn't allow) is not asked on every listing: the
// vendor said the same thing 1,609 times, and the provider's row kept the list
// it had anyway. The refusal is held for a while, said once, and the listing
// still reports it; a rate limit or a vendor failure is asked again.
func TestModelsRefusalHeldNotAskedAgain(t *testing.T) {
	sandbox(t)
	logPath := filepath.Join(t.TempDir(), "models.log")
	t.Setenv("MODELS_REFUSAL_LOG", logPath)
	dir := t.TempDir()
	spec := writePluginFile(t, dir, "refusing", refusalSource())
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := Add(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(ctx, "zed", map[string]any{"type": "api", "key": "zed-secret"}); err != nil {
		t.Fatal(err)
	}

	asked := func() int {
		t.Helper()
		b, err := os.ReadFile(logPath)
		if err != nil {
			return 0
		}
		return strings.Count(string(b), "asked\n")
	}

	first, err := Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := asked(); n != 1 {
		t.Fatalf("the first listing asked the models hook %d times, want 1", n)
	}
	var zed *Provider
	for i := range first {
		if first[i].ID == "zed" {
			zed = &first[i]
		}
	}
	if zed == nil || !zed.FellBack || !strings.Contains(zed.ListError, "402") {
		t.Fatalf("the refused list isn't reported: %+v", zed)
	}

	second, err := Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := asked(); n != 1 {
		t.Fatalf("the refusal was asked again on the next listing (%d times)", n)
	}
	zed = nil
	for i := range second {
		if second[i].ID == "zed" {
			zed = &second[i]
		}
	}
	if zed == nil || !zed.FellBack || !strings.Contains(zed.ListError, "402") {
		t.Fatalf("the held refusal isn't reported: %+v", zed)
	}
	if len(zed.Models) == 0 {
		t.Fatal("the list it had was dropped with the refusal")
	}
}
