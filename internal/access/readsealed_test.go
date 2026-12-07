package access

import (
	"os"

	"github.com/yetone/magpie/internal/seal"
)

// readPlain is os.ReadFile with the seal read off: caller-keys.json is
// sealed for the user on Windows (internal/seal), so a test that checks its
// contents reads the JSON it holds, not the sealed bytes. Off Windows the
// seal is the identity and the bytes are what the file always held.
func readPlain(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	return seal.Plain(b), err
}
