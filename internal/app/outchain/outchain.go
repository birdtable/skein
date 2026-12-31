// Package outchain is what a delivered note owes when its sender and its
// receiver share no chain of command and no lane: a warning for the
// sender and one count in the ledger. It never refuses a note. The ledger
// is the spec.LedgerAppender it is handed, the note a spec.InboxNote.
package outchain

import (
	"context"
	"fmt"
	"unicode/utf8"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Fleet is what a note between two of its agents is held to: its roster,
// the ledger it counts in, and where its warnings go.
type Fleet struct {
	Roster *domainroster.Formation
	Ledger spec.LedgerAppender
	Warn   func(format string, a ...any)
}

// Note is what a note from from to to earns unless the chain or a lane joins
// them: the warning and, unless dry, the count, one ledger line naming the
// receiver and the sender.
func (fl Fleet) Note(ctx context.Context, from, to string, dry bool) {
	f := fl.Roster
	if f.InChain(from, to) || f.InLane(from, to) {
		return
	}
	lead := to
	if a, ok := f.Agent(to); ok {
		lead = a.Parent()
	}
	text := from + " and " + to + " share no chain of command or lane"
	text += ": the note is delivered and counted; " + to + "'s lead is " + lead
	fl.Warn("%s", text)
	if !dry {
		_ = fl.Ledger.AppendLedger(ctx, f.Project, spec.LedgerEntry{Agent: to, Action: spec.LedgerOutOfChain, //nolint:errcheck // the note is posted; the count is a record of it
			Reason: "a note from " + from + " outside the chain and the lanes", By: from})
	}
}

// Posted is Fleet.Posted on the ledger the build wired under the state
// folder state; where none is wired, warn says the note went uncounted.
func Posted(ctx context.Context, state string, f *domainroster.Formation, to string, n spec.InboxNote, warn func(format string, a ...any)) {
	l, err := spec.WiredLedger(state)
	if err != nil {
		warn("the note is posted and not counted in the history: %v", err)
		return
	}
	Fleet{Roster: f, Ledger: l, Warn: warn}.Posted(ctx, to, n)
}

// Posted is what a posted note leaves behind: the ledger line, which a
// running watch reads and wakes on and which names the note's ticket, its
// work item, with the text kept in the inbox, out of the ledger; and
// Note's warning and count for a note outside the chain and the lanes.
func (fl Fleet) Posted(ctx context.Context, to string, n spec.InboxNote) {
	_ = fl.Ledger.AppendLedger(ctx, fl.Roster.Project, spec.LedgerEntry{Agent: to, Action: spec.LedgerSent, //nolint:errcheck // the note is posted; the watch's next round reads it
		Reason: fmt.Sprintf("a note from %s, %d characters", n.From, utf8.RuneCountInString(n.Text)), By: n.From, Ticket: n.Ticket})
	fl.Note(ctx, n.From, to, false)
}
