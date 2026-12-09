package tui

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	rosterread "github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// helperEnv makes the test binary run the app on its pty, for TestPtyXterm, instead of
// the tests.
const helperEnv = "SKEIN_TUI_PTY_HELPER"

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	machine.Wire(rosterread.StarterKinds{}) // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	if os.Getenv(helperEnv) != "" {
		if err := Run(New(widgets.Look{})); err != nil {
			panic(err) // the child failed, and its exit says so
		}
		os.Exit(0)
	}
	// the binary wires them (cmd/skein/wire_transcript.go, wire_claude.go),
	// so the screens read the transcripts as a person's would
	spec.RegisterTranscripts(transcript.Reader{})
	spec.RegisterSessionFiles(claude.SessionFiles{})
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
