package settings

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/seal"
)

// settings.json is sealed for the user the machine is on: on Windows the
// file on the disk is a DPAPI blob another account of the machine, or
// magpie on another machine, can't read back; elsewhere the seal is the
// identity and the file is the JSON it has always been. A generation
// magpie writes (sealed), and a plain one an older magpie left, read
// alike, and the last good generation is sealed too, so the GitHub token
// and the LAN key in the settings have no plaintext copy beside them.
func TestSettingsSealedForTheUser(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const token = "synthetic-github-token"
	sealed := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			if !seal.Sealed(b) {
				t.Fatalf("%s is not sealed: %q", path, b)
			}
			if json.Valid(b) {
				t.Fatalf("%s reads as plain JSON: a copy of it carries the credentials", path)
			}
			if bytes.Contains(b, []byte(token)) {
				t.Fatalf("%s holds the token in plain bytes", path)
			}
		} else if seal.Sealed(b) || !json.Valid(b) {
			t.Fatalf("off Windows %s is not the JSON it always was: %q", path, b)
		}
		return b
	}
	if err := Save(Settings{Theme: "dark", GitHubToken: token}); err != nil {
		t.Fatal(err)
	}
	sealed(Path())
	// the settings behind the seal, through the package's own read
	if s := Load(); s.Theme != "dark" || s.GitHubToken != token {
		t.Fatalf("Load after the seal: %+v", s)
	}
	// the next write keeps the generation before as its last good
	// generation, sealed too
	s := Load()
	s.Theme = "light"
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	sealed(Path())
	sealed(lastgood.Bak(Path()))
	if s := Load(); s.Theme != "light" || s.GitHubToken != token {
		t.Fatalf("Load after the second save: %+v", s)
	}
	// a plaintext generation an older magpie left still reads, and the
	// next write seals it
	plain := []byte(`{"theme":"light","githubToken":"` + token + `"}`)
	if err := os.WriteFile(Path(), plain, 0o600); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.Theme != "light" || s.GitHubToken != token {
		t.Fatalf("a plain generation: %+v", s)
	}
	if err := Save(Load()); err != nil {
		t.Fatal(err)
	}
	sealed(Path())
	sealed(lastgood.Bak(Path()))
}

// A settings.json that doesn't parse is kept aside before the save writes
// over it (lastgood.KeepBad); when that generation held the token in the
// clear, the copy beside the file is sealed too, its bytes kept: a broken
// file must not leave the credentials readable where a crash or an older
// magpie left them.
func TestSettingsBadCopyIsSealed(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	const token = "synthetic-badcopy-token"
	good := []byte(`{"theme":"dark","githubToken":"` + token + `"}`)
	broken := []byte(`{"theme":"dark","githubToken":"` + token + `"`)
	if err := os.WriteFile(lastgood.Bak(Path()), good, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), broken, 0o600); err != nil {
		t.Fatal(err)
	}
	// the last good generation lets the save go on over the broken file
	if err := Save(Settings{Theme: "light", GitHubToken: token}); err != nil {
		t.Fatal(err)
	}
	kept, _ := filepath.Glob(Path() + ".bad-*")
	if len(kept) != 1 {
		t.Fatalf("the broken settings were kept as %v", kept)
	}
	b, err := os.ReadFile(kept[0])
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(b) {
			t.Fatalf("%s is plaintext: %q", filepath.Base(kept[0]), b)
		}
		if bytes.Contains(b, []byte(token)) {
			t.Fatalf("%s holds the token in plain bytes", filepath.Base(kept[0]))
		}
	} else if !bytes.Equal(b, broken) {
		t.Fatalf("off Windows %s = %q, want %q", filepath.Base(kept[0]), b, broken)
	}
	if got := seal.Plain(b); !bytes.Equal(got, broken) {
		t.Fatalf("%s reads as %q, want the broken generation %q", filepath.Base(kept[0]), got, broken)
	}
}

// A settings.json an editor left with a byte-order mark is sealed on its
// first save without the mark before the seal's own: kept in place, so a
// hard link's other name has the sealed generation too, never the old
// plaintext settings.
func TestSettingsBOMSaveKeepsHardLinks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	const token = "synthetic-bom-hardlink-token"
	body := "\ufeff" + `{"theme":"dark","githubToken":"` + token + `"}`
	if err := os.WriteFile(Path(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(Dir(), "linked-settings.json")
	if err := os.Link(Path(), other); err != nil {
		t.Skip("no hard links here:", err)
	}
	s := Load()
	s.Theme = "light"
	if err := Save(s); err != nil {
		t.Fatal(err)
	}
	a, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(other)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("the hard link kept the generation before the save")
	}
	if runtime.GOOS == "windows" && !seal.Sealed(a) {
		t.Fatalf("the BOM file is not sealed: %q", a)
	}
	got := seal.Plain(bytes.TrimPrefix(a, []byte("\xef\xbb\xbf")))
	if !strings.Contains(string(got), `"theme": "light"`) || !strings.Contains(string(got), token) {
		t.Fatalf("the saved settings read as %s", got)
	}
	if s := Load(); s.Theme != "light" || s.GitHubToken != token {
		t.Fatalf("Load after the BOM save: %+v", s)
	}
}
