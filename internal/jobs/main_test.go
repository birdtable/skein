package jobs

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/machine"
)

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own. The stop tests start children, their own binary.
func TestMain(m *testing.M) {
	machine.Wire() // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER", "JOBS_STOP_HELPER", "JOBS_STOP_DIR", "JOBS_STOP_AGENT", "JOBS_STOP_COMMAND", "JOBS_STOP_PIDFILE"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
