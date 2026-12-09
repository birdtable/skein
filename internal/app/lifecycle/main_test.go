package lifecycle

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
	"github.com/birdtable/skein/internal/kernel/spec/configfake"
	"github.com/birdtable/skein/internal/machine"
)

// configs are the configs the tests' program keeps, a fleet's tables each
// state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var configs configfake.ByState

// bindings are the agents' bindings the tests' program keeps, a fleet's
// table each state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var bindings bindingfake.ByState

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	machine.Wire()               // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	config.Use(configs.Rows)     // the configs held in this process, as the binary reaches the Engine's tables (wire_dirs.go)
	bound.Use(bindings.Rows)     // the bindings held in this process, as the binary reaches the Engine's table (wire_dirs.go)
	inbox.Use(inbox.NewMemory()) // the notes held in this process, as the binary holds them in the Engine's table (wire_inbox.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// versions are the configuration versions kept under d's state folder, read
// back, in id order.
func versions(t *testing.T, d paths.Dirs) []configrecord.Config {
	t.Helper()
	var out []configrecord.Config
	for _, row := range configs.Of(d.State).Kept(spec.ConfigVersion) {
		c, err := configrecord.Decode(row.Key, row.Body)
		if err != nil {
			t.Fatalf("Decode(%s): %v", row.Key, err)
		}
		out = append(out, c)
	}
	return out
}
