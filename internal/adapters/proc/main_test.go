package proc

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own.
func TestMain(m *testing.M) {
	if os.Getenv(endsAtOnce) != "" { // the child of TestAStartedEnginesEndIsTold
		os.Exit(1)
	}
	if len(os.Args) == 2 && os.Args[1] == endsAtOnceArg { // the child of TestOnlyTheProcessTheLockNamesIsEnded
		os.Exit(1)
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
