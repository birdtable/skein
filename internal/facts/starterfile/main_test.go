package starterfile

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/machine"
)

// TestMain keeps the run's environment out of the tests, which have a HOME
// of their own.
func TestMain(m *testing.M) {
	machine.Wire() // the config files' reader, as cmd/skein wires it
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
