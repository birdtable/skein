package service

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain confines every test here: the agent or lander this runs under is
// not the one under test, and systemd-analyze, where it runs, is handed
// none of its environment. Only make's switches pass, and the tests have a
// HOME of their own.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
