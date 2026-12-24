package wire

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	theRun = readRun(os.Getenv) // for the live service test, which alone needs the account's own
	// as skein wires itself, before the run's variables are taken away
	Commands(Program{Getenv: os.Getenv, Hook: func() bool { return IsHook(os.Args[1:]) }})
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
