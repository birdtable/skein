package superset

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	rosterread "github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/machine"
)

// TestMain confines every test here: the agent or lander this runs under is
// not the one under test.
func TestMain(m *testing.M) {
	machine.Wire(rosterread.StarterKinds{}) // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
