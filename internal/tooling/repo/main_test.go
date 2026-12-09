package repo

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	rosterread "github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own.
func TestMain(m *testing.M) {
	machine.Wire(rosterread.StarterKinds{}) // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.Keep("DECOY_GIT_DIR", "HELPER_WORK", "HELPER_UNSCRUBBED"), testkit.Keep("LAYER_ROWS"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	isolate.CleanTools()
	os.Exit(code)
}
