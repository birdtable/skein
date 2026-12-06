package clitest

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain keeps the run's environment out of the tests, the shard's own
// variables kept for the children its tests start.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.Keep(ShardVars()...))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
