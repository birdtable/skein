package tmux

import (
	"os"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// hangEnv makes this test binary a program that answers nothing.
const hangEnv = "TMUX_TEST_HANG"

// TestMain confines every test here: the agent or lander this runs under is
// not the one under test.
func TestMain(m *testing.M) {
	if os.Getenv(hangEnv) != "" {
		time.Sleep(time.Minute) //nolint:forbidigo // the test ends this process by cancelling it
		os.Exit(0)
	}
	if out := os.Getenv(leavesEnv); out != "" {
		os.Exit(startsAway(out))
	}
	if len(os.Args) == 4 && os.Args[1] == outsideArg {
		os.Exit(runOutside(os.Args[2], os.Args[3]))
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER", "HOLDJOB_TEST_SLOT", "HOLDJOB_TEST_GROUP", hostedVar, outsideEnv), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
