package tui

import (
	"os"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/bindingfake"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// helperEnv makes the test binary run the app on its pty, for TestPtyXterm, instead of
// the tests.
const helperEnv = "SKEIN_TUI_PTY_HELPER"

// signalEnv makes that child send itself SIGINT once it has run a while, as a
// kill -INT from outside does, for TestPtyLeavesTheTerminalAsFound.
const signalEnv = "SKEIN_TUI_PTY_SIGNAL"

// noSignal is what that child prints where the system cannot send it one.
const noSignal = "SKEIN-NOSIGNAL"

// bindings are the agents' bindings the tests' program keeps, a fleet's
// table each state folder.
//
//nolint:gochecknoglobals // the program's store, as the binary's is the Engine's
var bindings bindingfake.ByState

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	machine.Wire() // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	if os.Getenv(helperEnv) != "" {
		if os.Getenv(signalEnv) != "" {
			// the interrupt comes once the app has drawn, as a kill from
			// outside would, and a timer leaves the app's loop free
			time.AfterFunc(3*time.Second, func() {
				if err := standin.Note(os.Getpid()).Signal(os.Interrupt); err != nil {
					// no interrupt was sent, so the test would wait for nothing: it
					// reads this and skips the case
					os.Stdout.WriteString(noSignal + " " + err.Error() + "\n") //nolint:forbidigo // cli.errors.3: the pty child, whose standard output the test reads
					os.Exit(3)
				}
			})
		}
		if err := Run(New(widgets.Look{})); err != nil {
			panic(err) // the child failed, and its exit says so
		}
		os.Exit(0)
	}
	// the binary wires them (cmd/internal/wire/wire_transcript.go, wire_claude.go),
	// so the screens read the transcripts as a person's would
	spec.RegisterTranscripts(transcript.Reader{})
	spec.RegisterSessionFiles(claude.SessionFiles{})
	bound.Use(bindings.Rows) // the bindings held in this process, as the binary reaches the Engine's table (wire_dirs.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
