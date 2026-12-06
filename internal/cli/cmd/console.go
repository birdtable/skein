package cmd

// The session every command prints through: go-console's ui, skein's one
// look (#3460). It holds what the old ui package held as package state (the
// dry run, the gap before an ending, the changes made), on one value.

import (
	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/ending"
	skeinui "github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// con is the session. Its one writer is SetConsole, which the root calls once
// with the session go-console made, before any command runs, and each test
// package's TestMain calls once before its tests. A command never assigns it.
// Until then it is a plain session on the process's streams, so a package
// that calls a command without the root still prints.
var con = NewConsole() //nolint:gochecknoglobals // the session, set once (SetConsole)

// NewConsole is a session in skein's words, colours and endings, with opts after them:
// what the root hands go-console, and what a test makes its own from.
func NewConsole(opts ...ui.SessionOption) *ui.Session {
	return ui.New(append([]ui.SessionOption{
		ui.WithMessages(skeinui.Words()), ui.WithTheme(skeinui.Theme()),
		// the closing words stay skein's (skeinui.End); Execute builds from this
		// table only what a command never reached, which the root's error page
		// answers first (#3460)
		ui.Endings(ending.Table(), ui.EndKinds{
			Failed: ending.Failed, Usage: ending.Usage, Declined: ending.Declined,
			Busy: ending.Busy, NotReady: ending.NotReady, Refused: ending.Refused,
		}),
		// --apply is the one flag go-console gives: a command marked ui.Writes
		// takes it, and it turns the session's dry run off. --json is skein's own.
		ui.FlagNames(ui.Flags{Apply: "apply"}),
	}, opts...)...)
}

// SetConsole makes s the session every command prints through. The root calls
// it once before any command runs, and a test package's TestMain once before
// its tests: never from a command, and never while one runs.
func SetConsole(s *ui.Session) {
	con = s
	skeinui.UseSession(s) // the closing words and Die print through it too
}

// Console is the session, for the root and the binary's wiring, which read it
// and never replace it.
func Console() *ui.Session { return con }

// InitAsker is what init's wizard asks through: the session, or a test's
// stand-in that backs out at a question, which lines can't (#3460).
type InitAsker interface {
	AskForText(title, description, initial string, check func(string) error) (string, bool)
	Pick(title string, choices []ui.Choice, flag string) (string, bool)
}
