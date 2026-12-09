package nowline_test

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	rosterread "github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/machine"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	machine.Wire(rosterread.StarterKinds{}) // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
