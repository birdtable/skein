package cmd

// A sender's held notes: send --held without --apply lists them, and send
// --withdraw takes one back while it is held.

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

// withdraw lists the notes the caller has held for o.Name, or takes one back.
// Only the sender, skein's notes in its name too, and the operator any.
func withdraw(ctx context.Context, d paths.Dirs, o SendOptions) int {
	fl, code := openFleetIn(ctx, d, o.File)
	if fl == nil {
		return code
	}
	fl = askedBy(ctx, fl)
	if code := declared(fl, o.Name); code != 0 {
		return code
	}
	from := callerOf(ctx)
	all, _, err := inbox.Held(fl.Dirs, fl.Roster.Project, o.Name)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s's inbox: %v", o.Name, err))
	}
	mine := all[:0:0]
	for _, n := range all {
		if n.From == from || from == formation.Operator {
			mine = append(mine, n)
		}
	}
	if o.Withdraw == "" {
		for _, n := range mine {
			first, _, _ := strings.Cut(n.Text, "\n")
			con.Info("%s  %s  from %s  %s", n.ID, n.At.UTC().Format("Jan 2 15:04Z"), n.From, first)
		}
		listed := fmt.Sprintf("%s held for %s, %d of which %s may withdraw", plural(len(all), "note", "notes"), o.Name, len(mine), from)
		if len(all) == 0 {
			return ui.End(ui.Done(listed))
		}
		return ui.End(ui.NeedsYou(listed, applyLine(heldLine(o.Name))))
	}
	i := slices.IndexFunc(mine, func(n inbox.Note) bool { return n.ID == o.Withdraw })
	if i < 0 {
		if j := slices.IndexFunc(all, func(n inbox.Note) bool { return n.ID == o.Withdraw }); j >= 0 {
			return ending.As(ending.Refused, ui.Die("the note %s was sent by %s, and only its sender withdraws it", o.Withdraw, all[j].From))
		}
		return ending.As(ending.Usage, ui.Die("no note %s is held for %s: it was delivered already, withdrawn, or never posted. %s lists what is held", o.Withdraw, o.Name,
			names.Expand(names.Tool+" {send} "+o.Name+" --held")))
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou(fmt.Sprintf("would withdraw the note %s held for %s", o.Withdraw, o.Name),
			applyLine(names.Expand(names.Tool+" {send} "+o.Name+" --withdraw "+o.Withdraw+" --apply"))))
	}
	n, at, why := mine[i], fleetNow(), "withdrawn by "+from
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

// heldLine is the line that delivers the notes held for name.
func heldLine(name string) string {
	return names.Expand(names.Tool + " {send} " + name + " --held --apply")
}
