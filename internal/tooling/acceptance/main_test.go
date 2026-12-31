package acceptance

import (
	"os"
	"sync"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// TestMain keeps the run's environment out of the suite.
func TestMain(m *testing.M) {
	machine.Wire() // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	code, err := testkit.Main(warmed{m}, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.Keep("SKEIN_SMOKE_ARCHIVE", "SKEIN_BENCH_LOAD", "SKEIN_BUDGET_SCALE", "SKEIN_BUDGET_FIXTURES", spec.EnvConfined), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// warmed runs m once skein, skein-engine and the stand-ins are built, side
// by side, inside Main's isolation and before m.Run starts the time limit.
type warmed struct{ m *testing.M }

// Run builds them, then runs the tests.
func (w warmed) Run() int {
	var wg sync.WaitGroup
	wg.Go(func() { warm.skein = clitest.Warm() })
	wg.Go(func() { warm.engine = enginetest.Warm() != "" })
	wg.Go(func() { warm.standin = standin.Warm() != "" })
	wg.Wait()
	warm.beside = enginetest.WarmBeside()
	return enginetest.Reaped(w.m.Run())
}

// warm is what TestMain built before the tests.
var warm struct { //nolint:gochecknoglobals // set once by TestMain, before any test
	skein, engine, standin bool
	beside                 error // why the programs are not beside skein
}

// skein, skein-engine and the stand-ins are built before the tests start, so
// the first case to start an Engine does not pay 7 to 8 s of builds on its
// own clock, where ten shuffled runs of it are held to the time they are
// given.
//
// What it costs when this fails: whichever case runs first takes the
// builds, reads as an 18 s case on CI, and runs out of its time under load.
// And with skein-engine beside skein only once some case put it there, a
// case whose command starts the Engine passes or fails by the order they ran.
func TestTheProgramsAreBuiltBeforeTheCases(t *testing.T) {
	t.Parallel()
	if !warm.skein || !warm.engine || !warm.standin {
		t.Errorf("TestMain built skein %v, skein-engine %v, the stand-in %v", warm.skein, warm.engine, warm.standin)
	}
	if warm.beside != nil {
		t.Errorf("TestMain did not put skein-engine beside skein: %v", warm.beside)
	}
}
