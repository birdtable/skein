package cmd

// The notes held for an agent: send --held --dry-run lists them all, and send
// --withdraw takes one back, or all, while they are held: the caller's own, and
// any an agent sent to one under it.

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
	from, mine, withdraws := callerOf(ctx), 0, withdrawer(ctx, fl, o.Name)
	for _, n := range all {
		first, _, _ := strings.Cut(n.Text, "\n")
		mark := ""
		if withdraws(n) {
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

// withdrawAll is the --withdraw that takes every note the caller may.
const withdrawAll = "all"

// withdrawer is whether the caller may take back a note held for agent: its sender,
// skein's notes in its name too, a lead over agent (under) any but a person's, whose
// words are gone once it is, and the operator any. An agent of another project leads
// nobody here.
func withdrawer(ctx context.Context, fl *crew, agent string) func(inbox.Note) bool {
	from := callerOf(ctx)
	project, _, err := asker(ctx)
	leads := err == nil && (project == "" || project == fl.Roster.Project) && under(parents(fl), agent, from)
	return func(n inbox.Note) bool {
		return n.From == from || from == formation.Operator || leads && n.From != formation.Operator
	}
}

// withdraw takes back the note o.Withdraw held for o.Name, or each the caller may take
// (withdrawAll), and wakes nobody.
func withdraw(ctx context.Context, d paths.Dirs, o SendOptions) int {
	fl, held, code := heldFor(ctx, d, o)
	if code != 0 {
		return code
	}
	asked := held
	if o.Withdraw != withdrawAll {
		i := slices.IndexFunc(held, func(n inbox.Note) bool { return n.ID == o.Withdraw })
		if i < 0 {
			return ending.As(ending.Usage, ui.Die("no note %s is held for %s: it was delivered already, withdrawn, or never posted. %s lists what is held", o.Withdraw, o.Name,
				names.Expand(names.Tool+" {send} "+o.Name+" --held --dry-run")))
		}
		asked = held[i : i+1]
	}
	if len(asked) == 0 {
		return ui.End(ui.Done(nothingHeld + o.Name))
	}
	may := withdrawer(ctx, fl, o.Name)
	take := slices.DeleteFunc(slices.Clone(asked), func(n inbox.Note) bool { return !may(n) })
	if len(take) == 0 {
		if asked[0].From == formation.Operator {
			return ending.As(ending.Refused, ui.Die("the note %s was sent by a person, and only its sender withdraws it: ask a person to", asked[0].ID))
		}
		return ending.As(ending.Refused, ui.Die("the note %s was sent by %s, and only its sender, a lead over %s or a person withdraws it", asked[0].ID, asked[0].From, o.Name))
	}
	what, left := "the note "+take[0].ID, ""
	if o.Withdraw == withdrawAll {
		what = plural(len(take), "note", "notes")
	}
	if n := len(asked) - len(take); n > 0 {
		left = fmt.Sprintf("; still held, not yours to withdraw: %s", plural(n, "note", "notes"))
		if slices.ContainsFunc(asked, func(n inbox.Note) bool { return n.From == formation.Operator }) {
			left += ", a person's among them"
		}
	}
	if con.DryRun() {
		return dryRan(fmt.Sprintf("nothing withdrawn: it would take back %s held for %s%s", what, o.Name, left))
	}
	if err := dropHeld(ctx, fl, o.Name, take); err != nil {
		return ending.As(ending.Failed, ui.Die("could not withdraw %s: %v", what, err))
	}
	return ui.End(ui.Done(fmt.Sprintf("withdrew %s held for %s%s", what, o.Name, left)))
}

// dropHeld takes take out of agent's inbox as one act, with a ledger line for each that
// says who sent it and who took it back.
func dropHeld(ctx context.Context, fl *crew, agent string, take []inbox.Note) error {
	from, at := callerOf(ctx), fleetNow()
	why := "withdrawn by " + from
	ids := make([]string, 0, len(take))
	for _, n := range take {
		ids = append(ids, n.ID)
	}
	return step.Act(ctx, func(ctx context.Context) error {
		if err := inbox.Drop(ctx, fl.Dirs, fl.Roster.Project, agent, spec.LetGo{IDs: ids, At: at, Why: why}); err != nil {
			return err
		}
		for _, n := range take {
			_ = ledger.AppendDone(ctx, fl.Dirs, ledger.DropLine(at, fl.Roster.Project, agent, n.ID, n.From, n.Ticket, why, from)) //nolint:errcheck // the note is out; the ledger line is its record
		}
		return nil
	})
}
