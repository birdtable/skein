package cmd

// The notes held for an agent: send --held --dry-run lists them all, and send
// --withdraw takes one of the caller's back while it is held.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// listHeld lists every note held for o.Name, in the order they are delivered,
// with the ones the caller may take back marked, then says what delivering
// them would do. Nothing is written, and an agent that would not be woken
// leaves the list as good as it is: only what could not be read fails.
func listHeld(ctx context.Context, d paths.Dirs, o SendOptions) int {
	fl, all, code := heldFor(ctx, d, o)
	if code != 0 {
		return code
	}
	from, mine := callerOf(ctx), 0
	for _, n := range all {
		first, _, _ := strings.Cut(n.Text, "\n")
		mark := ""
		if withdraws(from, n) {
			mark = ", yours to --withdraw"
			mine++
		}
		con.Info("%s  %s  from %s%s  %s", n.ID, n.At.UTC().Format("Jan 2 15:04Z"), n.From, mark, first)
	}
	said := false
	code = ui.Rewording(func(e ui.Ending) ui.Ending {
		said = true
		if len(all) == 0 {
			return e
		}
		word, listed := e.Word(), fmt.Sprintf("%s held for %s, %d of which %s may withdraw", plural(len(all), "note", "notes"), o.Name, mine, from)
		if e.What() == nothingHeld+o.Name { // the sweep takes each out first
			return ui.Done(listed + "; none would be delivered: each is dropped, as said above")
		}
		if e.Short() {
			word = ui.NeedsYou("", "").Word()
		}
		return ui.Worded(word, listed+"; "+e.What(), e.Next())
	}, func() int { return wake(ctx, fl, o.Name, 0, false) })
	if said {
		return 0
	}
	return code
}

// heldFor is the fleet and the notes held for o.Name, oldest first.
func heldFor(ctx context.Context, d paths.Dirs, o SendOptions) (*crew, []inbox.Note, int) {
	fl, code := openFleetIn(ctx, d, o.File)
	if fl == nil {
		return nil, nil, code
	}
	fl = askedBy(ctx, fl)
	if code := declared(fl, o.Name); code != 0 {
		return nil, nil, code
	}
	all, _, err := inbox.Held(fl.Dirs, fl.Roster.Project, o.Name)
	if err != nil {
		return nil, nil, ending.As(ending.Failed, ui.Die("could not read %s's inbox: %v", o.Name, err))
	}
	return fl, all, 0
}

// withdraws is whether from may take n back: its sender, skein's notes in its
// name too, and the operator any.
func withdraws(from string, n inbox.Note) bool { return n.From == from || from == formation.Operator }

// withdraw takes back the note o.Withdraw held for o.Name.
func withdraw(ctx context.Context, d paths.Dirs, o SendOptions) int {
	fl, all, code := heldFor(ctx, d, o)
	if code != 0 {
		return code
	}
	from := callerOf(ctx)
	i := slices.IndexFunc(all, func(n inbox.Note) bool { return n.ID == o.Withdraw })
	if i < 0 {
		return ending.As(ending.Usage, ui.Die("no note %s is held for %s: it was delivered already, withdrawn, or never posted. %s lists what is held", o.Withdraw, o.Name,
			names.Expand(names.Tool+" {send} "+o.Name+" --held --dry-run")))
	}
	if !withdraws(from, all[i]) {
		return ending.As(ending.Refused, ui.Die("the note %s was sent by %s, and only its sender withdraws it", o.Withdraw, all[i].From))
	}
	if con.DryRun() {
		return dryRan(fmt.Sprintf("nothing withdrawn: it would take back the note %s held for %s", o.Withdraw, o.Name))
	}
	n, at, why := all[i], fleetNow(), "withdrawn by "+from
	if err := step.Act(ctx, func(ctx context.Context) error {
		if err := inbox.Drop(ctx, fl.Dirs, fl.Roster.Project, o.Name, spec.LetGo{IDs: []string{n.ID}, At: at, Why: why}); err != nil {
			return err
		}
		_ = ledger.AppendDone(ctx, fl.Dirs, ledger.DropLine(at, fl.Roster.Project, o.Name, n.ID, n.From, n.Ticket, why, from)) //nolint:errcheck // the note is out; the ledger line is its record
		return nil
	}); err != nil {
		return ending.As(ending.Failed, ui.Die("could not withdraw the note %s: %v", n.ID, err))
	}
	return ui.End(ui.Done(fmt.Sprintf("withdrew the note %s held for %s", n.ID, o.Name)))
}
