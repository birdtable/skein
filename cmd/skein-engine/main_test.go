package main

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	spec.RegisterProjectRows(projectfake.At) // the registry of projects is rows of the Engine's database, one fake a state folder
	code, err := testkit.Main(warmed{m}, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// warmed runs m once skein-engine is built, inside Main's isolation and
// before m.Run starts the time limit.
type warmed struct{ m *testing.M }

// Run builds it, then runs the tests.
func (w warmed) Run() int {
	warmedEngine = program.Path()
	return w.m.Run()
}

// warmedEngine is skein-engine as TestMain built it, empty when the build
// failed.
var warmedEngine string //nolint:gochecknoglobals // set once by TestMain, before any test

// skein-engine is built before the tests start, so the first test to start
// one does not pay the build on its own clock.
//
// What it costs when this fails: whichever test runs first takes a build of
// seconds, and ten shuffled runs of it run out of their time under load.
func TestTheEngineIsBuiltBeforeTheTests(t *testing.T) {
	t.Parallel()
	if warmedEngine == "" {
		t.Error("TestMain built no skein-engine before the tests")
	}
}
