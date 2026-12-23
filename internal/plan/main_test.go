package plan

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/spec/configfake"
	"github.com/birdtable/skein/internal/machine"
)

// configs are the configs the tests' program keeps, a fleet's tables each
// state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var configs configfake.ByState

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	machine.Wire()                 // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	configrecord.Use(configs.Rows) // the configs held in this process, as the binary reaches the Engine's tables (wire_dirs.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
