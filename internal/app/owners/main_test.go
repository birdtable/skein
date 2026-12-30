package owners

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/machine"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	spec.RegisterProjectRows(projectfake.At) // the registry of projects is rows of the Engine's database, one fake a state folder
	registry.Wire()                          // the build wires the registry in cmd/skein (wire_registry.go)
	machine.Wire()                           // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	registry.Wire()                          // the build wires the registry in cmd/skein (wire_registry.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
