// Package outchain is what a delivered note owes when its sender and its
// receiver share no chain of command and no lane (G-522): a warning for the
// sender and one count in the ledger. It never refuses a note.
package outchain

import (
	"fmt"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Note is what a note from from to to earns unless the chain or a lane joins
// them: warn is given the warning and, unless dry, the count is written, one ledger line
// naming the receiver and the sender.
func Note(d paths.Dirs, f *formation.Formation, from, to string, dry bool, warn func(format string, a ...any)) {
	if f.InChain(from, to) || f.InLane(from, to) {
		return
	}
	lead := to
	if a, ok := f.Agent(to); ok {
		lead = a.Parent()
	}
	text := from + " and " + to + " share no chain of command or lane"
	text += ": the note is delivered and counted; " + to + "'s lead is " + lead
	warn("%s", text)
	if !dry {
		_ = ledger.Append(d, ledger.Line{Project: f.Project, Agent: to, Action: ledger.OutOfChain, //nolint:errcheck // the note is posted; the count is a record of it
			Reason: "a note from " + from + " outside the chain and the lanes", By: from})
	}
}

// Posted is what a posted note leaves behind: the ledger line, which a
// running watch reads and wakes on and which names the note's ticket, its
// work item (#1629), with the text kept in the inbox, out of the ledger; and
// Note's warning and count for a note outside the chain and the lanes.
func Posted(d paths.Dirs, f *formation.Formation, to string, n inbox.Note, warn func(format string, a ...any)) {
	_ = ledger.Append(d, ledger.Line{Project: f.Project, Agent: to, Action: ledger.Sent, //nolint:errcheck // the note is posted; the watch's next round reads it
		Reason: fmt.Sprintf("a note from %s, %d characters", n.From, utf8.RuneCountInString(n.Text)), By: n.From, Ticket: n.Ticket})
	Note(d, f, n.From, to, false, warn)
}
