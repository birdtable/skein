package ssh

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain confines every test here: the agent or lander this runs under is
// not the one under test.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
