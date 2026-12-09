package hook

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own. The events a test writes are the build's event source, as the
// binary wires skein-engine's rows, so talk reads a focus a test wrote.
func TestMain(m *testing.M) {
	inbox.Use(inbox.NewMemory()) // the notes held in this process, as the binary holds them in the Engine's table (wire_inbox.go)
	spec.RegisterEvents(func(state string) spec.EventSource { return spool.Source{Dirs: paths.Dirs{State: state}} })
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
