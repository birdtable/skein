package ledger

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own. Started as a child
// that asChild names, the binary is that child and runs no test.
func TestMain(m *testing.M) {
	if asChild != nil {
		if code, ok := asChild(); ok {
			os.Exit(code)
		}
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// asChild is set by a file whose test starts this binary as a child: it
// runs the child and answers true where the environment names one.
var asChild func() (code int, ok bool) //nolint:gochecknoglobals // helper-child: set by the file whose test starts this binary as a child
