package cmd

// A send's one ending: once the note is in the agent's inbox, the run ends
// on words that say so and exits 0, whatever came of the wake after it.

import (
	"strings"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// posted is run, the wake of name for a note just posted to it, ended in
// words that say the note is posted. It exits 0: the note is stored, and a
// caller that reads the code would send it again.
func posted(name string, run func() int) int {
	ended := false
	code := ui.Rewording(func(e ui.Ending) ui.Ending {
		ended = true
		return postedEnd(name, e)
	}, run)
	if !ended { // it failed with an error of its own, or said nothing
		if code == ending.Code(ending.Done) {
			ui.End(ui.Done(notePosted))
		} else {
			ui.End(postedEnd(name, ui.Failed("the error above says why")))
		}
	}
	return ending.Code(ending.Done)
}

// notePosted opens each ending of a send whose note is in the inbox.
const notePosted = "the note is posted"

// postedEnd is e, a wake's ending, as the send that made it ends. A wake
// refused or failed did not undo the note, so the send is not refused: the
// note waits, and sending it again would post it twice. The wake's cause
// stays the send's: the run's last line names it.
func postedEnd(name string, e ui.Ending) ui.Ending {
	what := strings.TrimPrefix(e.What(), enginecmd.ErrUntaken.Error()+": ")
	if !e.Short() {
		return ui.Worded(e.Word(), notePosted+"; "+what, e.Next()).Because(e.Reason())
	}
	if !strings.Contains(what, "woken") {
		what = name + " is not woken: " + what
	}
	return ui.NeedsYou(waitsIn(name)+", so don't send it again; "+what, e.Next()).Because(e.Reason())
}
