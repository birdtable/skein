package hook

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/eventbook"
)

// book is the events the tests send, the build's event source as the binary
// wires skein-engine's rows, so talk reads a focus a test sent.
var book eventbook.Book //nolint:gochecknoglobals // the build's one event source, wired once for the package

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own.
func TestMain(m *testing.M) {
	book.Register()
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
