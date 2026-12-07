package settings

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/seal"
	"github.com/yetone/magpie/internal/steady"
)

// stateFiles are the files under magpie's folder whose contents are
// credentials: each one's writer seals its generation for the user
// (internal/seal, Windows), so a copy or a backup of one is sealed as it
// is carried over, never plainer than the file magpie writes. A file
// another program reads in the clear (plugin-auth.json, read by the plugin
// host) is not among them.
var stateFiles = []string{
	"settings.json",    // the GitHub token, the LAN key, OTel's headers
	"providers.json",   // the providers' keys
	"logins.json",      // the accounts' refresh tokens
	"migrations.json",  // the sign-ins a move carried over
	"mcp-signins.json", // the MCP servers' tokens
	"caller-keys.json", // the gateway keys made for other callers
	"web-page.json",    // the key that opens the page
	"sync.json",        // the sync server's password and passphrase
	"plugins.json",     // a plugin's options may hold a token or a key
	"library.json",     // an MCP server's env and headers may hold one
	"stash.json",       // an agent's original config, which may hold a key
}

// Migrate carries the files of an install that predates the name over:
// ~/.config/dial and ~/.cache/dial become ~/.config/magpie and
// ~/.cache/magpie. It copies rather than moves, so a dial that is still
// running keeps working, and it only fills folders that do not exist yet.
// The old folders can be deleted once nothing uses them. A portable
// magpie has only its own data folder and copies nothing in.
//
// It also seals the copies and backups that an older magpie left
// plaintext, before anything reads them: the state files it copies, and
// the .bak and .bad-<time> generations of every state file (lastgood).
// A portable magpie's own backups are sealed too.
func Migrate() {
	if Portable() == "" {
		old := filepath.Join(filepath.Dir(Dir()), "dial")
		if _, err := os.Stat(Dir()); os.IsNotExist(err) {
			copyTree(old, Dir())
			sealCopiedState(Dir())
		}
		cache := appdir.Getenv("XDG_CACHE_HOME")
		if cache == "" {
			home, _ := os.UserHomeDir()
			cache = filepath.Join(home, ".cache")
		}
		copyTree(filepath.Join(cache, "dial"), filepath.Join(cache, "magpie"))
	}
	for _, name := range stateFiles {
		if err := lastgood.SealBackups(filepath.Join(Dir(), name), 0o600); err != nil {
			log.Printf("magpie: %s: a backup couldn't be sealed: %v", name, err)
		}
		sealPlainState(filepath.Join(Dir(), name))
	}
}

// sealPlainState seals a state file an older magpie left plaintext, before
// anything reads it: a library or a plugin list may go unsaved for a long
// time, and its credentials aren't to wait for that next save. A file that
// isn't the valid JSON its reader takes (one cut short) is left as it was:
// sealing it would only make the doubt opaque. Off Windows the seal is the
// identity, so nothing is written.
func sealPlainState(p string) {
	if seal.NotWindows {
		return
	}
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 || seal.Sealed(b) || !json.Valid(b) {
		return
	}
	sealed, err := seal.Seal(b)
	if err != nil {
		log.Printf("magpie: %s: couldn't be sealed: %v", filepath.Base(p), err)
		return
	}
	if err := steady.WriteFile(p, sealed, 0o600); err != nil {
		log.Printf("magpie: %s: the sealed file couldn't be written: %v", filepath.Base(p), err)
	}
}

// sealCopiedState seals the copies of an older install's state files that
// hold credentials, as their own writers seal them. A file already sealed,
// empty or missing is left as it is; a failure leaves the copy as it was,
// as the rest of the migration does. Off Windows the seal is the identity,
// so nothing is written.
func sealCopiedState(dst string) {
	if seal.NotWindows {
		return
	}
	for _, name := range stateFiles {
		p := filepath.Join(dst, name)
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 || seal.Sealed(b) {
			continue
		}
		sealed, err := seal.Seal(b)
		if err != nil {
			log.Printf("magpie: %s: the copy couldn't be sealed: %v", name, err)
			continue
		}
		if err := steady.WriteFile(p, sealed, 0o600); err != nil {
			log.Printf("magpie: %s: the sealed copy couldn't be written: %v", name, err)
		}
	}
}

// copyTree copies src into dst, files and modes alike, when src exists and
// dst does not. Errors are not reported: the worst case is a fresh start,
// which is what a missing folder means anyway.
func copyTree(src, dst string) {
	if _, err := os.Stat(dst); err == nil {
		return
	}
	if fi, err := os.Stat(src); err != nil || !fi.IsDir() {
		return
	}
	_ = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = os.MkdirAll(out, info.Mode().Perm())
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer in.Close()
		f, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return nil
		}
		defer f.Close()
		_, _ = io.Copy(f, in)
		return nil
	})
}
