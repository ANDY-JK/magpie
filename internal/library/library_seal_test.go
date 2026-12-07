package library

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/seal"
	"github.com/yetone/magpie/internal/settings"
)

// library.json keeps each MCP server's env and headers, which may hold a
// token or a key: the generation is sealed for the user as providers.json
// is, and what was written reads back whole.
func TestLibrarySealedAtRest(t *testing.T) {
	sandbox(t)
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	l.MCP = append(l.MCP, &Server{
		Name: "svc", Transport: "http", URL: "https://svc.example.invalid/",
		Env:     map[string]string{"TOKEN": "sk-env-own"},
		Headers: map[string]string{"Authorization": "Bearer sk-hdr-own"},
		Agents:  []string{},
	})
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(b) {
			t.Fatalf("library.json is not sealed on Windows: %q", b)
		}
	} else if seal.Sealed(b) {
		t.Fatal("off Windows the file is sealed")
	}
	got, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := got.server("svc")
	if s == nil {
		t.Fatal("the server didn't read back")
	}
	if s.Env["TOKEN"] != "sk-env-own" || s.Headers["Authorization"] != "Bearer sk-hdr-own" {
		t.Fatalf("the server's credentials read back as %v %v", s.Env, s.Headers)
	}
}

// A plain library.json an older magpie left still reads, and the next save
// seals it.
func TestPlainLibraryStillReadsAndIsSealedByTheNextSave(t *testing.T) {
	sandbox(t)
	plain := `{"instructions":{"text":"","agents":[]},"mcp":[{"name":"old","transport":"http","url":"https://old.example.invalid/","headers":{"X-Key":"sk-old"},"agents":[]}],"skills":[],"hooks":[]}`
	if err := os.MkdirAll(filepath.Dir(path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path(), []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if s := l.server("old"); s == nil || s.Headers["X-Key"] != "sk-old" {
		t.Fatalf("a plain library read as %+v", l.MCP)
	}
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && !seal.Sealed(b) {
		t.Fatalf("the next save left library.json plain: %q", b)
	}
}

// A library an older magpie left plaintext is sealed at start-up, before
// anything reads it: a library may go unsaved for a long time, and its MCP
// servers' env and headers aren't to wait for that next save.
func TestMigrateSealsPlainLibrary(t *testing.T) {
	sandbox(t)
	plain := `{"instructions":{"text":"","agents":[]},"mcp":[{"name":"old","transport":"http","url":"https://old.example.invalid/","headers":{"X-Key":"sk-old"},"agents":[]}],"skills":[],"hooks":[]}`
	if err := os.MkdirAll(filepath.Dir(path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path(), []byte(plain), 0o600); err != nil {
		t.Fatal(err)
	}
	settings.Migrate()
	b, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && !seal.Sealed(b) {
		t.Fatalf("library.json is still plaintext after Migrate: %q", b)
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if s := l.server("old"); s == nil || s.Headers["X-Key"] != "sk-old" {
		t.Fatalf("the migrated library read as %+v", l.MCP)
	}
}

// The export mirror is for reading and copying, so it must not be a
// plainer copy of the secrets library.json is sealed to keep: a token or
// key in a server's env or headers, and its OAuth app's client secret, are
// left out; reading the mirror back keeps the library's own values.
func TestExportMirrorLeavesSecretsOut(t *testing.T) {
	sandbox(t)
	if _, err := SaveServer("", Server{
		Name: "stdio-svc", Transport: "stdio", Command: "npx",
		Env:    map[string]string{"TOKEN": "sk-env-own", "PLAIN": "yes"},
		Agents: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveServer("", Server{
		Name: "http-svc", Transport: "http", URL: "https://svc.example.invalid/",
		Headers: map[string]string{"Authorization": "Bearer sk-hdr-own", "Accept": "application/json"},
		OAuth:   &OAuthApp{ClientID: "client-id", ClientSecret: "sk-oauth-own"},
		Agents:  []string{},
	}); err != nil {
		t.Fatal(err)
	}
	dir, _, _, err := ExportFiles()
	if err != nil {
		t.Fatal(err)
	}
	envBody := read(t, filepath.Join(dir, "mcp", "stdio-svc.json"))
	httpBody := read(t, filepath.Join(dir, "mcp", "http-svc.json"))
	all := envBody + httpBody
	for _, secret := range []string{"sk-env-own", "sk-hdr-own", "sk-oauth-own"} {
		if strings.Contains(all, secret) {
			t.Fatalf("the export mirror wrote %q: %s", secret, all)
		}
	}
	if !strings.Contains(all, exportRedacted) {
		t.Fatalf("the export mirror doesn't say a secret was left out: %s", all)
	}
	if !strings.Contains(envBody, "yes") || !strings.Contains(httpBody, "application/json") {
		t.Fatalf("a value that isn't a secret was left out: %s", all)
	}
	// reading it back unchanged is no change, not a library stripped of
	// the secrets the mirror never wrote
	rep, err := ImportFiles(false)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Same != 2 || rep.Updates != 0 || rep.Adds != 0 {
		t.Fatalf("the mirror read back as %+v, want the same entries", rep)
	}
	// a hand edit updates the entry, its secrets kept
	edited := strings.Replace(httpBody, "https://svc.example.invalid/", "https://svc.example.invalid/new", 1)
	if edited == httpBody {
		t.Fatalf("the export mirror has no URL to edit: %s", httpBody)
	}
	if err := os.WriteFile(filepath.Join(dir, "mcp", "http-svc.json"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if rep, err := ImportFiles(true); err != nil || rep.Updates != 1 {
		t.Fatalf("the edited mirror read back as %+v %v", rep, err)
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if s := l.server("stdio-svc"); s == nil || s.Env["TOKEN"] != "sk-env-own" || s.Env["PLAIN"] != "yes" {
		t.Fatalf("the mirror's placeholders wiped the env's secret: %+v", s)
	}
	s := l.server("http-svc")
	if s == nil || s.URL != "https://svc.example.invalid/new" {
		t.Fatalf("the edited URL didn't reach the library: %+v", s)
	}
	if s.Headers["Authorization"] != "Bearer sk-hdr-own" || s.OAuth == nil || s.OAuth.ClientSecret != "sk-oauth-own" {
		t.Fatalf("the mirror's placeholders wiped the library's secrets: %+v", s)
	}
}
