package ledger

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Port is the ledger under Dirs as the spec.LedgerAppender port: the
// Orchestrator's code reaches it there and imports no facts/ledger.
type Port struct{ Dirs paths.Dirs }

var _ spec.LedgerAppender = Port{}

// AppendLedger is AppendContext of e as a Line of project.
func (p Port) AppendLedger(ctx context.Context, project string, e spec.LedgerEntry) error {
	return AppendContext(ctx, p.Dirs, Line{At: e.At, Project: project, Agent: e.Agent, Action: e.Action,
		Reason: e.Reason, By: e.By, Ticket: e.Ticket, Machine: e.Machine})
}

// Register wires the ledger under each state folder as the build's.
func Register() func() {
	return spec.RegisterLedger(func(state string) spec.LedgerAppender { return Port{Dirs: paths.Dirs{State: state}} })
}
