package spool

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain keeps the run's environment out of the tests, the children that
// append among them.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.Keep("SPOOL_APPEND_DIR", "SPOOL_APPEND_WHO", "SPOOL_APPEND_N"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
