package cmd

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// read is the loop's Read of this fleet, over this machine; readKept is
// send's and start's, from what the Engine's worker kept while it is young,
// its age said (loop.Crew.ReadKept). Each reads every agent's held notes
// in one list (inbox.ReadOnce) and asks for the ledger once (ledgerOnce).
func (fl *crew) read(ctx context.Context) {
	defer inbox.ReadOnce(fl.Dirs, fl.Roster.Project)()
	_, end := fl.ledgerOnce()
	defer end()
	fl.shareLived(ctx)
	fl.Read(ctx, fl.reading())
}

// readAgents is read of names alone, the rest taken from was, the crew of
// the round before, or of this one where the round read some already; false
// where it can't be, and the fleet is to be read whole
// (loop.Crew.ReadAgents). already is the agents the round read before these.
func (fl *crew) readAgents(ctx context.Context, was *crew, names, already []string) bool {
	defer inbox.ReadOnce(fl.Dirs, fl.Roster.Project)()
	r := fl.reading()
	r.of, r.was = names, was.report
	fl.budgets, fl.of = was.budgets, slices.Concat(already, names)
	return fl.ReadAgents(ctx, r, &was.Crew, names)
}

func (fl *crew) readKept(ctx context.Context) {
	defer inbox.ReadOnce(fl.Dirs, fl.Roster.Project)()
	past, end := fl.ledgerOnce()
	defer end()
	fl.shareLived(ctx)
	fl.AgentRows = fl.sendsRows(ctx)
	if fl.AgentRows != nil {
		fl.Given = takeCounted(fl.Dirs, fl.Roster.Project)
	}
	printEach(con.Note, "", fl.ReadKept(ctx, fl.reading(), past))
}

// sendsRows is the Engine's agent rows for a send's own process, which
// vouch for an older kept world (loop.Crew.ReadKept): nil for any other
// command and for the Engine's worker's run of a send, which read as
// before, and where no reader is wired.
func (fl *crew) sendsRows(ctx context.Context) func(context.Context) ([]spec.AgentState, error) {
	if fl.SweepOnly == "" || commandOf(ctx) != nil {
		return nil
	}
	return statusread.AgentStatesOf(EngineReads, fl.Dirs.State, fl.Roster.Project)
}

// reading is the Host's side of a fleet's read.
type reading struct {
	fl *crew
	at *bound.Round
	// of is the agents the read is of and was the status the others are
	// taken from: none is the whole fleet.
	of  []string
	was StatusReport
}

// reading starts a read's round, which has taken nothing of the Engine yet.
func (fl *crew) reading() reading {
	return reading{fl: fl, at: bound.NewRound(fl.Dirs, fl.Roster.Project, readInstances)}
}

// readInstances is every instance run kept for project, by name, in one
// call: an error where the list cannot be read.
func readInstances(ctx context.Context, d paths.Dirs, project string) (m map[string]spec.Instance, err error) {
	err = launchRowsOf(ctx, d, func(ctx context.Context, rows spec.LaunchRows) (e error) {
		m, e = bound.Instances(ctx, rows, project)
		return e
	})
	return m, err
}
