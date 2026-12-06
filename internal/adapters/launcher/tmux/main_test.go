package tmux

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain confines every test here: the agent or lander this runs under is
// not the one under test.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER", "HOLDJOB_TEST_SLOT", "HOLDJOB_TEST_GROUP"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
