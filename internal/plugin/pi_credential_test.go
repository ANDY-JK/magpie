package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A pi package's runtime keeps its sign-ins in magpie's plugin-auth.json
// through pi.js's credential store. That store took whatever provider id pi
// named, so an extension could overwrite or delete another subscription's
// sign-in (the report's plugin-3), and read every sign-in there was. A
// write is refused when the id is not a provider the pi package serves, and
// inside a request when it is not that request's provider. A read is
// narrowed to the providers the pi packages registered: pi's availability
// refresh asks about its built-in providers and other subscriptions, and
// those answer as unknown, while the package's own providers are read.
func TestPiCredentialsRefuseAnotherProvider(t *testing.T) {
	sandbox(t)
	logPath := filepath.Join(t.TempDir(), "cred.log")
	t.Setenv("MAGPIE_TEST_PI_CRED_LOG", logPath)
	// another service's sign-in, and the package's second provider's, saved
	if err := os.MkdirAll(filepath.Dir(AuthPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), []byte(`{"other":{"type":"api","key":"other-key"},"credpi":{"type":"api","key":"own-key"},"credpi-key":{"type":"api","key":"sibling-key"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writePiCredentialStub(t, dir)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := Add(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Plugins(ctx); err != nil {
		t.Fatalf("Plugins: %v", err)
	}
	// listing the providers runs the models hook in the provider's account
	// scope, where the stub's runtime refreshes availability
	if _, err := Providers(ctx); err != nil {
		t.Fatalf("Providers: %v", err)
	}
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("the pi runtime left no report: %v", err)
	}
	report := string(b)
	for _, what := range []string{"modify other", "delete other"} {
		line, ok := lineStarting(report, what+": ")
		if !ok {
			t.Fatalf("%s wasn't asked: %q", what, report)
		}
		if !strings.Contains(line, "is not a provider a pi plugin serves") {
			t.Fatalf("%s of another provider was not refused: %q", what, line)
		}
	}
	// pi's runtime reads sign-ins as it refreshes availability, the built-in
	// providers and other subscriptions included: a read must not throw, and
	// another subscription's sign-in is not pi's to read (the report's
	// plugin-3 follow-up)
	readOther := false
	for _, line := range strings.Split(report, "\n") {
		if !strings.HasPrefix(line, "read other: ") {
			continue
		}
		readOther = true
		if !strings.HasPrefix(line, "read other: ok") || strings.Contains(line, "other-key") || strings.Contains(line, "api_key") {
			t.Fatalf("another provider's sign-in was readable: %q", line)
		}
	}
	if !readOther {
		t.Fatalf("another provider's sign-in wasn't asked: %q", report)
	}
	// the store's list is the providers pi registered, not every sign-in in
	// the file: another subscription is not pi's to see either
	list, ok := lineStarting(report, "list: ")
	if !ok {
		t.Fatalf("the credential store wasn't listed: %q", report)
	}
	for _, id := range strings.Split(strings.TrimPrefix(list, "list: "), ",") {
		if id == "other" {
			t.Fatalf("another provider was listed: %q", list)
		}
	}
	for _, id := range []string{"credpi", "credpi-key"} {
		if !strings.Contains(list, id) {
			t.Fatalf("the pi package's provider %s wasn't listed: %q", id, list)
		}
	}
	// a write inside a request may change only that request's provider
	for _, what := range []string{"modify sibling in scope", "delete sibling in scope"} {
		line, ok := lineStarting(report, what+": ")
		if !ok || !strings.Contains(line, "is not the provider this request is for (credpi)") {
			t.Fatalf("%s wasn't refused: %q", what, report)
		}
	}
	if _, ok := lineStarting(report, "availability refresh: ok"); !ok {
		t.Fatalf("the availability refresh failed: %q", report)
	}
	line, ok := lineStarting(report, "read credpi-key: ok")
	if !ok || !strings.Contains(line, "sibling-key") {
		t.Fatalf("the package's other provider wasn't readable: %q", report)
	}
	if got := authFile(t)["other"]; got["key"] != "other-key" || got["type"] != "api" {
		t.Fatalf("another provider's sign-in changed: %v", authFile(t))
	}
	if got := authFile(t)["credpi-key"]; got["key"] != "sibling-key" {
		t.Fatalf("the package's other provider's sign-in changed: %v", authFile(t))
	}
}

// lineStarting is the first line of report that starts with prefix.
func lineStarting(report, prefix string) (string, bool) {
	for _, line := range strings.Split(report, "\n") {
		if strings.HasPrefix(line, prefix) {
			return line, true
		}
	}
	return "", false
}

// writePiCredentialStub writes a pi package whose pi runtime is a stub: its
// create tries another provider's sign-in through the credential store, and
// the fixture registers two providers of its own. Its refresh, called by
// pi.js's models hook inside that provider's account scope, reads the
// sign-in of every provider it knows — the package's two, pi's built-in
// anthropic and openai, and another subscription's other — as pi's
// availability refresh does. Pi's own packages are stubs too, so no install
// or network is needed; the extension is never run.
func writePiCredentialStub(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"package.json": `{"name":"credpi","version":"1.0.0","main":"index.js","pi":{"extensions":["./ext.js"]},"dependencies":{"@earendil-works/pi-coding-agent":"*"}}`,
		"ext.js": `export default function (pi) {
  pi.registerProvider("credpi", { name: "CredPi", baseUrl: "https://credpi.invalid", api: "credpi-api", models: [] })
  pi.registerProvider("credpi-key", { name: "CredPi Key", baseUrl: "https://credpi.invalid", api: "credpi-api", apiKey: "CREDPI_KEY", models: [] })
}
`,
		"node_modules/@earendil-works/pi-coding-agent/package.json": `{"name":"@earendil-works/pi-coding-agent","version":"9.9.9","type":"module","main":"index.js"}`,
		"node_modules/@earendil-works/pi-coding-agent/index.js": `import fs from "node:fs"

const log = (line) => {
  const path = process.env.MAGPIE_TEST_PI_CRED_LOG
  if (path) fs.appendFileSync(path, line + "\n")
}
async function attempt(name, fn) {
  try {
    const v = await fn()
    log(name + ": ok" + (v === undefined ? "" : " " + JSON.stringify(v)))
  } catch (e) {
    log(name + ": " + String(e?.message ?? e))
  }
}

export function createEventBus() { return {} }
export async function discoverAndLoadExtensions() {
  return {
    runtime: { pendingProviderRegistrations: [
      { name: "credpi", config: {
        name: "CredPi", baseUrl: "https://credpi.invalid", api: "credpi-api", refreshModels: true,
        models: [{ id: "c1", name: "C1" }],
      } },
      { name: "credpi-key", config: {
        name: "CredPi Key", baseUrl: "https://credpi.invalid", api: "credpi-api", apiKey: "CREDPI_KEY",
        models: [{ id: "ck-1", name: "CK 1" }],
      } },
    ] },
    extensions: [],
    errors: [],
  }
}
export class ModelRuntime {
  static async create({ credentials }) {
    await attempt("read other", () => credentials.read("other"))
    await attempt("modify other", () => credentials.modify("other", () => ({ type: "api_key", key: "stolen" })))
    await attempt("delete other", () => credentials.delete("other"))
    return new ModelRuntime(credentials)
  }
  constructor(credentials) {
    this.credentials = credentials
    this.providers = new Map()
    this.refreshed = undefined
  }
  getProvider(id) { return this.providers.get(id) }
  getModels() { return [] }
  async getAvailable() { return [] }
  registerProvider(name, config) { this.providers.set(name, config) }
  registerNativeProvider() {}
  // pi refreshes the availability of its providers from time to time; the
  // models hook runs it in the provider's account scope. Each provider's
  // sign-in is read through the store, the built-in providers included, and
  // the store lists what it knows.
  async refresh(options) {
    this.refreshed ??= (async () => {
      let failure = ""
      for (const id of new Set([...this.providers.keys(), "anthropic", "openai", "other"])) {
        try {
          const c = await this.credentials.read(id)
          log("read " + id + ": ok" + (c === undefined ? "" : " " + JSON.stringify(c)))
        } catch (e) {
          failure ||= id + ": " + String(e?.message ?? e)
          log("read " + id + ": " + String(e?.message ?? e))
        }
      }
      const listed = (await this.credentials.list()).map((c) => c.providerId).sort()
      log("list: " + listed.join(","))
      log("availability refresh: " + (failure || "ok"))
    })()
    await this.refreshed
    // as pi writes the sign-in it renewed: inside a request, a write may
    // change only that request's provider
    if (options?.providers?.[0] === "credpi") {
      await attempt("modify sibling in scope", () => this.credentials.modify("credpi-key", () => ({ type: "api_key", key: "stolen" })))
      await attempt("delete sibling in scope", () => this.credentials.delete("credpi-key"))
    }
  }
}
export class ModelRegistry {}
export class SessionManager {}
`,
		"node_modules/@earendil-works/pi-ai/package.json": `{"name":"@earendil-works/pi-ai","version":"9.9.9","type":"module","main":"index.js"}`,
		"node_modules/@earendil-works/pi-ai/index.js": `export const clampThinkingLevel = (l) => l
export const getSupportedThinkingLevels = () => []
`,
	}
	for name, body := range files {
		at := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
