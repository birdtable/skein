package root

import (
	"errors"
	"os"
	"testing"

	look "github.com/birdtable/go-console/ui"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestMain confines every test of the command tree: claude is the fake, there is no
// account switcher and no machine.toml, so no test reads the machine's. It sets
// only the environment: each adapter the tree's tests need is wired in an init
// of a wire_<adapter>_test.go of its own, as cmd/skein wires the binary (X-204).
func TestMain(m *testing.M) {
	spec.RegisterProjectRows(projectfake.At) // the registry of projects is rows of the Engine's database, one fake a state folder
	// the agent or lander this runs under is not the one under test
	code, err := testkit.Main(tests(func() int {
		tmp, err := os.MkdirTemp("", "skein-cmd-test")
		if err != nil {
			panic(err)
		}
		claudeStandIn, err := clitest.FakeClaude()
		if err != nil {
			panic(err)
		}
		for k, v := range map[string]string{"SKEIN_CLAUDE": claudeStandIn, "SKEIN_CSWAP_DIR": tmp + "/no-switcher"} {
			if err := os.Setenv(k, v); err != nil {
				panic(err)
			}
		}
		// skein's folders, each by its own variable or both by one
		own := isolate.FolderVars()
		if err := errors.Join(os.Setenv(own.Config, tmp), os.Setenv(own.State, tmp+"/state")); err != nil {
			panic(err)
		}
		// the tests' session, set once before any test, as Execute sets the run's
		cmd.SetConsole(session(look.Terminal{}))
		code := m.Run()
		_ = os.RemoveAll(tmp)
		return code
	}), testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// tests is the package's own setup and then its tests, run inside Main's
// isolation as m.Run is: what it sets in the environment is the tests'.
type tests func() int

// Run runs them.
func (f tests) Run() int { return f() }
