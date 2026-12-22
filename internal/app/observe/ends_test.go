package observe_test

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/plan"
)

// ending is a ledger that says every agent's last run ended one way.
type ending struct{ asked, finished bool }

func (e ending) Ending(string) (bool, bool) { return e.asked, e.finished }
func (ending) Runs(string) plan.Runs        { return plan.Runs{} }

// How each last run ended is read from the ledger and the exit status, or
// not at all, and a context that was not read is unread, never 0.
//
// What it costs when this fails: an agent that finished is resumed on its
// done ticket, or one whose context can't be read is taken for empty.
func TestEndsReadsHowARunEndedOrNothing(t *testing.T) {
	t.Parallel()
	zero, one := 0, 1
	for name, c := range map[string]struct {
		log  ending
		err  error
		exit *int
		want string
	}{
		"asked to stand down": {log: ending{asked: true}, exit: &zero, want: plan.EndedAsked},
		"finished":            {log: ending{finished: true}, exit: &one, want: plan.EndedOwn},
		"exit 0":              {exit: &zero, want: plan.EndedOwn},
		"exit 1":              {exit: &one},
		"unread ledger":       {err: errors.New("unread"), exit: &zero},
	} {
		w := plan.World{Observed: map[string]plan.Observed{"hub": {Dead: true, Exit: c.exit}}}
		observe.Ends(&w, observe.Endings{
			Log:     func() (observe.EndLog, error) { return c.log, c.err },
			Cleared: func(string) bool { return true },
			Context: func(string) (int64, bool) { return 0, false },
		})
		if o := w.Observed["hub"]; o.Ended != c.want || !o.Cleared {
			t.Errorf("%s: ended %q, cleared %v, want %q", name, o.Ended, o.Cleared, c.want)
		}
		if used, ok := w.Context("hub"); ok {
			t.Errorf("%s: an unread context reads as %d", name, used)
		}
	}
}
