package assets

import (
	"os"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own: the ledger and the snapshots are
// magpie's files in the user's config folder, never the real one.
func TestMain(m *testing.M) { os.Exit(testenv.Run(m)) }
