package widgets

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
	// registers -update, so `go test ./internal/surfaces/tui/... -update` runs here too
	_ "github.com/birdtable/go-console/uitest/golden"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
