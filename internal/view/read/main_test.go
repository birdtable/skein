package read_test

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
	"github.com/birdtable/skein/internal/kernel/spec/configfake"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/machine"
)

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
// own.
func TestMain(m *testing.M) {
	spec.RegisterProjectRows(projectfake.At) // the registry of projects is rows of the Engine's database, one fake a state folder
	machine.Wire()                           // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	// the binary wires them (cmd/internal/wire/wire_transcript.go, wire_claude.go)
	spec.RegisterTranscripts(transcript.Reader{})
	spec.RegisterSessionFiles(claude.SessionFiles{})
	bound.Use(bindings.Rows) // the bindings held in this process, as the binary reaches the Engine's table (wire_dirs.go)
	configrecord.Use(configs.Rows)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
