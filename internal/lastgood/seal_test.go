package lastgood

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/seal"
)

// A generation sealed for the user reads back as the bytes it holds, not
// as a file that doesn't parse: the seal is read off before the validity
// check and the bytes are given as they were sealed.
func TestReadUnsealsASealedGeneration(t *testing.T) {
	p := setup(t)
	good := []byte(`[{"agent":"codex","user":"a@x.com"}]`)
	sealed, err := seal.Seal(good)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, sealed, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Read(p, JSON)
	if err != nil || !bytes.Equal(got, good) {
		t.Fatalf("a sealed file read as %q, %v; want %q", got, err, good)
	}
}

// A file sealed for another account of the machine, or on another one,
// is unknown and says why: not a file that doesn't parse, which a writer
// would read as empty and write over.
func TestFallbackNamesAFileSealedElsewhere(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the seal is the identity off Windows")
	}
	p := setup(t)
	good := []byte(`[{"agent":"codex","user":"a@x.com"}]`)
	sealed, err := seal.Seal(good)
	if err != nil {
		t.Fatal(err)
	}
	sealed[len(sealed)-1] ^= 0xff // another user's machine can't open this
	if err := os.WriteFile(p, sealed, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = Read(p, JSON)
	var uerr *UnreadableError
	if !errors.As(err, &uerr) || !bytes.Contains([]byte(uerr.Error()), []byte("sealed and this account can't open it")) {
		t.Fatalf("a file sealed elsewhere read as %v", err)
	}
}

// SealBackups seals the last good generation a writer kept from an older
// magpie's plaintext file in place, its bytes kept: on Windows it is a
// DPAPI blob another account of the machine can't read back; elsewhere the
// seal is the identity and the .bak is the bytes it always was. What it
// seals is still what a read of a file that doesn't read gives.
func TestSealBackupsSealsTheLastGoodGeneration(t *testing.T) {
	p := setup(t)
	good := []byte(`[{"agent":"codex","user":"a@x.com","token":"synthetic-refresh"}]` + "\n")
	if err := os.WriteFile(Bak(p), good, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SealBackups(p, 0o600); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(Bak(p))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(bak) {
			t.Fatalf(".bak is plaintext: %q", bak)
		}
		if bytes.Contains(bak, []byte("synthetic-refresh")) {
			t.Fatal(".bak holds the sign-in in plain bytes")
		}
	} else if !bytes.Equal(bak, good) {
		t.Fatalf("off Windows .bak = %q, want %q", bak, good)
	}
	if got := seal.Plain(bak); !bytes.Equal(got, good) {
		t.Fatalf(".bak reads as %q, want %q", got, good)
	}
	// a generation already sealed is left as it is, never sealed twice
	before := append([]byte(nil), bak...)
	if err := SealBackups(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(Bak(p)); !bytes.Equal(after, before) {
		t.Fatal("a sealed .bak was written again")
	}
	// and it is still the good generation a bad file reads from
	if err := os.WriteFile(p, zeros(10783), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(p, JSON); err != nil || !bytes.Equal(got, good) {
		t.Fatalf("the bad file read as %q, %v; want its sealed backup", got, err)
	}
}

// SealBackups seals the bad generations a write kept aside (path.bad-*)
// when they are plaintext too: a copy of a generation that held
// credentials is no plainer than the file. The bytes are kept, and a
// generation sealed already or empty is not written again.
func TestSealBackupsSealsBadCopies(t *testing.T) {
	p := setup(t)
	plain := []byte(`{"agent":"codex","token":"synthetic-badcopy-token"}`)
	bad := p + ".bad-20261205-120000"
	if err := os.WriteFile(bad, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	sealedBad := p + ".bad-20261205-120001"
	already, err := seal.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sealedBad, already, 0o600); err != nil {
		t.Fatal(err)
	}
	empty := p + ".bad-20261205-120002"
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SealBackups(p, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(bad)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if !seal.Sealed(got) {
			t.Fatalf("%s is plaintext: %q", filepath.Base(bad), got)
		}
		if bytes.Contains(got, []byte("synthetic-badcopy-token")) {
			t.Fatalf("%s holds the token in plain bytes", filepath.Base(bad))
		}
	} else if !bytes.Equal(got, plain) {
		t.Fatalf("off Windows %s = %q, want %q", filepath.Base(bad), got, plain)
	}
	if back := seal.Plain(got); !bytes.Equal(back, plain) {
		t.Fatalf("%s reads as %q, want %q", filepath.Base(bad), back, plain)
	}
	if after, _ := os.ReadFile(sealedBad); !bytes.Equal(after, already) {
		t.Fatal("a sealed bad copy was written again")
	}
	if fi, err := os.Stat(empty); err != nil || fi.Size() != 0 {
		t.Fatalf("an empty bad copy was written: %v %v", fi, err)
	}
}

// SealBackups leaves what isn't there alone, and Keep leaves a plaintext
// file's .bak plaintext: a program other than magpie reads one (the plugin
// host's plugin-auth.json), and a write that keeps a file another program
// reads in the clear must not take that from it.
func TestKeepKeepsTheBackupsGeneration(t *testing.T) {
	p := setup(t)
	plain := []byte(`[{"agent":"codex"}]`)
	if err := os.WriteFile(p, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Keep(p, JSON, 0o600); err != nil {
		t.Fatal(err)
	}
	if bak, _ := os.ReadFile(Bak(p)); !bytes.Equal(bak, plain) {
		t.Fatalf("a plaintext file's .bak became %q, want the plaintext it was", bak)
	}
	// a file with none gets none
	q := setup(t)
	if err := SealBackups(q, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Bak(q)); !os.IsNotExist(err) {
		t.Fatalf("SealBackups made a .bak: %v", err)
	}
	// a sealed generation is kept sealed, and reads back as the bytes it
	// holds
	current := []byte(`["current"]`)
	sealedMain, err := seal.Seal(current)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, sealedMain, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Keep(p, JSON, 0o600); err != nil {
		t.Fatal(err)
	}
	bak, err := os.ReadFile(Bak(p))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && !seal.Sealed(bak) {
		t.Fatalf("a sealed generation's .bak is plaintext: %q", bak)
	}
	if got := seal.Plain(bak); !bytes.Equal(got, current) {
		t.Fatalf(".bak reads as %q, want the sealed generation %q", got, current)
	}
}

// A bad generation already sealed beside the file is the same generation:
// keeping the same bytes again finds it through the seal, never a second
// copy under a new second.
func TestSealedBadCopyIsNotKeptAgain(t *testing.T) {
	p := setup(t)
	bad := []byte(`{"half`)
	name, err := KeepBad(p, bad)
	if err != nil {
		t.Fatal(err)
	}
	// what a writer's SealBackups does next
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := seal.Seal(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, sealed, 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := KeepBad(p, bad)
	if err != nil || again != name {
		t.Fatalf("the same bad generation kept again as %q: %v", again, err)
	}
}
