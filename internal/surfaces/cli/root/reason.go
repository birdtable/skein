package root

// A run's last line, on a failure: why, in a token a script reads, and
// whether running it again can help.

import (
	"cmp"
	"fmt"

	"github.com/birdtable/skein/internal/cli/cmd"
	reasonwords "github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// reasonLine is the last line of a run that exited code: "reason: <token>
// · retry: safe|no|after N s". The token is the one the run's ending named;
// a failure whose ending named none takes the cause its command gave as it
// returned (ui.Cause), and one with neither its kind's. A run that did what
// it could (0) says one only where its ending named a cause, or its command
// the queue, which a start says whatever it exits; a run whose code is another program's (ui.Passed) never does.
// "" for no line.
func reasonLine(code int, ended *ui.Ending, cause reasons.Token, passed bool) string {
	t := runToken(code, ended, cause, passed)
	if t == "" {
		return ""
	}
	return reasonwords.ReasonLineOf(t)
}

// runToken is the token a run's last line names, as reasonLine says, and
// "" for none.
func runToken(code int, ended *ui.Ending, cause reasons.Token, passed bool) reasons.Token {
	if passed {
		return ""
	}
	var t reasons.Token
	if ended != nil {
		t = ended.Reason()
	}
	if t == "" && (code != 0 || cause == reasons.CauseQueued) {
		t = cmp.Or(cause, reasonwords.ForKind(ending.KindOf(code)))
	}
	return t
}

// sayReason prints the run's reason line last, on stderr, so a --json run's
// stdout stays its objects alone.
func sayReason(code int) {
	line := reasonLine(code, ui.Ended.Load(), ui.Cause.Load(), ui.Passed.Load())
	if line == "" {
		return
	}
	_, errOut := cmd.Console().Passthrough()
	_, _ = fmt.Fprintln(errOut, line) //nolint:errcheck // a stderr that fails has no one to tell
}
