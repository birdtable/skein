package hooktoken

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain keeps the run's environment out of the tests.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
