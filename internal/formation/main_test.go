package formation

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/machine"
)

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own.
func TestMain(m *testing.M) {
	machine.Wire() // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// base and builder are a roster's top keys and one [[agent]] block, which
// the tests of what formation reads build their files from.
const base = `fleet    = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 2
`

const builder = `
[[agent]]
name     = "builder"
role     = "builder"
repo     = "acme/shop"
worktree = "builder"
`
