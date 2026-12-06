package root

import (
	"testing"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/tooling/ask"
)

// useConsole makes s the session for t and puts the one before it back after.
// Only a serial test calls it: a top-level test that calls t.Parallel waits
// for every serial one to finish, so no parallel test meets the swap, and a
// repo test refuses it in a file that calls t.Parallel (#3460).
func useConsole(t *testing.T, s *look.Session) {
	t.Helper()
	was := cmd.Console()
	t.Cleanup(func() { cmd.SetConsole(was) })
	cmd.SetConsole(s)
}

// atTerminal makes p the person at the session's terminal for t: every
// question asked as plain lines, which p reads and answers.
func atTerminal(t *testing.T, p *ask.Person) {
	t.Helper()
	useConsole(t, cmd.NewConsole(look.On(look.Terminal{Interactive: true, Accessible: true}), look.In(p), look.Out(p), look.Err(p)))
}
