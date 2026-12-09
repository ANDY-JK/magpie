package appdir

import (
	"os"
	"path/filepath"
	"testing"
)

// magpie's folders and the files named from them are joined once, not on
// every read of a file, and a folder changed since is seen at once.
func TestFoldersJoinedOnce(t *testing.T) {
	t.Setenv("APPIMAGE", "")
	r := root(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(r, "cfg"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(r, "cache"))
	t.Cleanup(func() { UseExecutable("") })
	UseExecutable("")

	// A folder read costs the environment look anyway; joining it again
	// costs more, as filepath.Join allocates. Each is held to the cost of
	// the environment read alone: how much that is moves with the Go
	// runtime, the comparison doesn't.
	for name, f := range map[string]struct{ call, env func() }{
		"Config": {func() { Config() }, func() { os.Getenv("XDG_CONFIG_HOME") }},
		"Cache":  {func() { Cache() }, func() { os.Getenv("XDG_CACHE_HOME") }},
	} {
		f.call()
		if n, env := testing.AllocsPerRun(20, f.call), testing.AllocsPerRun(20, f.env); n > env {
			t.Errorf("%s with the folders unchanged: %.0f allocations, the environment read alone is %.0f: the folder is joined on every read", name, n, env)
		}
	}
	// A name the cache holds is given back without allocating.
	dir := Cache()
	JoinFile(dir, "openai", ".json")
	if n := testing.AllocsPerRun(20, func() { JoinFile(dir, "openai", ".json") }); n > 0 {
		t.Errorf("JoinFile with the folders unchanged: %.0f allocations", n)
	}
	if got, want := JoinFile(Join(Cache(), "models"), "openai", ".json"), filepath.Join(r, "cache", "magpie", "models", "openai.json"); got != want {
		t.Errorf("JoinFile = %q, want %q", got, want)
	}

	t.Setenv("XDG_CACHE_HOME", filepath.Join(r, "other"))
	if got, want := Cache(), filepath.Join(r, "other", "magpie"); got != want {
		t.Errorf("a cache folder changed since: %q, want %q", got, want)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv(homeVar(), filepath.Join(r, "home"))
	if got, want := Config(), filepath.Join(r, "home", ".config", "magpie"); got != want {
		t.Errorf("under the home folder: %q, want %q", got, want)
	}
}
