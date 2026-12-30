package claude

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/machine"
)

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own, so a test reads nothing of the session that runs it.
func TestMain(m *testing.M) {
	machine.Wire()                            // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	managedHere = func() string { return "" } // no test reads the machine's managed file
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
