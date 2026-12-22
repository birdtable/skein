package probe

import (
	"os"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// loud is the argument that makes this binary a probe's program.
const loud = "probe-test-loud"

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own.
func TestMain(m *testing.M) {
	// Run as a probe's program, the test binary writes much and fails.
	if len(os.Args) == 2 && os.Args[1] == loud {
		_, _ = os.Stdout.WriteString(strings.Repeat("noise line\n", 6000) + "the end\n") //nolint:forbidigo // a test's program writes to its own stdout
		os.Exit(1)
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
