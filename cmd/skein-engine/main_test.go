package main

import (
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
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

// Run builds it and skein-database, and gives both the names and the one
// folder a release does, since skein-database lets only the skein-engine
// beside it write; then it runs the tests.
func (w warmed) Run() int {
	if err := placeBoth(); err != nil {
		warmedNot = err
	}
	return w.m.Run()
}

// placeBoth has program be skein-engine beside skein-database. A shard's child
// finds the links its sibling made.
func placeBoth() error {
	engine, database := program.Path(), enginetest.Database.Path()
	if engine == "" || database == "" {
		return errors.New("skein-engine or skein-database could not be built: " + program.Run("-h").Stderr + enginetest.Database.Run("-h").Stderr)
	}
	at := appengine.Beside(engine)
	for to, from := range map[string]string{at: engine, appengine.DatabaseBeside(at): database} {
		if err := os.Link(from, to); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	program = testkit.Program(at)
	return nil
}

// warmedNot is why TestMain could not put the two programs in their places.
var warmedNot error //nolint:gochecknoglobals,errname // set once by TestMain, before any test

// skein-engine is built before the tests start, so the first test to start
// one does not pay the build on its own clock.
//
// What it costs when this fails: whichever test runs first takes a build of
// seconds, and ten shuffled runs of it run out of their time under load.
func TestTheEngineIsBuiltBeforeTheTests(t *testing.T) {
	t.Parallel()
	if warmedNot != nil {
		t.Errorf("TestMain put no skein-engine with skein-database beside it before the tests: %v", warmedNot)
	}
}
