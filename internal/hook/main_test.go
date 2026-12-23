package hook

import (
	"os"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
	"github.com/birdtable/skein/internal/kernel/spec/configfake"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/eventbook"
)

// book is the events the tests send, the build's event source as the binary
// wires skein-engine's rows, so talk reads a focus a test sent.
var book eventbook.Book //nolint:gochecknoglobals // the build's one event source, wired once for the package

// bindings are the agents' bindings the tests' program keeps, a fleet's
// table each state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var bindings bindingfake.ByState

// configs are the configs the tests' program keeps, a fleet's tables each
// state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var configs configfake.ByState

// TestMain keeps the run's environment out of the tests: no SKEIN_ or GIT_
// variable of the agent or lander that started them, and a HOME of their
// own. A short git read past three seconds is the machine, not the code: a
// hosted macOS runner's first reads of a test ran past it, and the roster
// gate, which takes a repo it can't read for some other repo's, said not
// fleet.
func TestMain(m *testing.M) {
	gitread.SetTimeout(2 * time.Minute)
	spec.RegisterProjectRows(projectfake.At) // the registry of projects is rows of the Engine's database, one fake a state folder
	machine.Wire()                           // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	book.Register()
	inbox.Use(inbox.NewMemory()) // the notes held in this process, as the binary holds them in the Engine's table (wire_inbox.go)
	bound.Use(bindings.Rows)     // the bindings held in this process, as the binary reaches the Engine's table (wire_dirs.go)
	configrecord.Use(configs.Rows)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
