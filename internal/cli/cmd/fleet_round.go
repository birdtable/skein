package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// read is the loop's Read of this fleet, over this machine; readKept is
// send's and start's, from what the Engine's worker kept while it is young,
// its age said (loop.Crew.ReadKept). Each reads every agent's held notes
// in one list (inbox.ReadOnce).
func (fl *crew) read(ctx context.Context) {
	defer inbox.ReadOnce(fl.Dirs, fl.Roster.Project)()
	fl.Read(ctx, fl.reading())
}

func (fl *crew) readKept(ctx context.Context) {
	defer inbox.ReadOnce(fl.Dirs, fl.Roster.Project)()
	fl.AgentRows = fl.sendsRows()
	printEach(con.Note, "", fl.ReadKept(ctx, fl.reading()))
}

// sendsRows is the Engine's agent rows for a send's own process, which
// vouch for an older kept world (loop.Crew.ReadKept): nil for any other
// command and for the Engine's worker's run of a send, which read as
// before, and where no reader is wired.
func (fl *crew) sendsRows() func(context.Context) ([]spec.AgentState, error) {
	if fl.SweepOnly == "" || act.Load() != nil {
		return nil
	}
	return statusread.AgentStatesOf(EngineReads, fl.Dirs.State, fl.Roster.Project)
}

// reading is the Host's side of a fleet's read.
type reading struct {
	fl *crew
	at *bound.Round
}

// reading starts a read's round, which has taken nothing of the Engine yet.
func (fl *crew) reading() reading {
	return reading{fl, bound.NewRound(fl.Dirs, fl.Roster.Project, readInstances)}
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
