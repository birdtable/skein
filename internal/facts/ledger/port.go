package ledger

import (
	"context"
	"time"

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

var _ spec.LedgerBook = Port{}

// WriteLine is AppendDone of l.
func (p Port) WriteLine(ctx context.Context, l spec.LedgerLine) error {
	return AppendDone(ctx, p.Dirs, LineOf(l))
}

// LedgerLines is Read of project, each line as a spec.LedgerLine.
func (p Port) LedgerLines(project string) ([]spec.LedgerLine, int, error) {
	return specLines(Read(p.Dirs, project))
}

// LedgerLinesPicked is ReadPick of project, each line as a spec.LedgerLine.
func (p Port) LedgerLinesPicked(project string, pick spec.LedgerPick) ([]spec.LedgerLine, int, error) {
	return specLines(ReadPick(p.Dirs, project, pick))
}

// specLines is a read's lines, each as a spec.LedgerLine.
func specLines(lines []Line, bad int, err error) ([]spec.LedgerLine, int, error) {
	if err != nil {
		return nil, bad, err
	}
	out := make([]spec.LedgerLine, len(lines))
	for i, l := range lines {
		out[i] = l.Spec()
	}
	return out, bad, nil
}

var _ spec.LedgerTail = Port{}

// LedgerLinesAfter is ReadAfter of project, each line since as a
// spec.LedgerLine.
func (p Port) LedgerLinesAfter(project string, after int) (tail []spec.LedgerLine, total, bad int, err error) {
	return specTail(ReadAfter(p.Dirs, project, after))
}

var _ spec.LedgerPast = Port{}

// LedgerLinesPast is ReadPast of project, each line past after as a
// spec.LedgerLine.
func (p Port) LedgerLinesPast(project string, after int) (tail []spec.LedgerLine, total, bad int, err error) {
	return specTail(ReadPast(p.Dirs, project, after))
}

// specTail is a read's tail, each line as a spec.LedgerLine.
func specTail(lines []Line, total, bad int, err error) (tail []spec.LedgerLine, _, _ int, _ error) {
	if err != nil {
		return nil, 0, bad, err
	}
	tail = make([]spec.LedgerLine, len(lines))
	for i, l := range lines {
		tail[i] = l.Spec()
	}
	return tail, total, bad, nil
}

// LineOf is l as a Line, its chain left for the ledger to fill.
func LineOf(l spec.LedgerLine) Line {
	return Line{At: l.At, Project: l.Project, Agent: l.Agent, Action: l.Action, Reason: l.Reason, By: l.By,
		Config: l.Config, Session: l.Session, Ticket: l.Ticket, Account: l.Account, Fresh: l.Fresh, PastLimit: l.PastLimit}
}

// Spec is l as a spec.LedgerLine, without its chain.
func (l Line) Spec() spec.LedgerLine {
	return spec.LedgerLine{At: l.At, Project: l.Project, Agent: l.Agent, Action: l.Action, Reason: l.Reason, By: l.By,
		Config: l.Config, Session: l.Session, Ticket: l.Ticket, Account: l.Account, Fresh: l.Fresh, PastLimit: l.PastLimit}
}

// LedgerAgent is the line's agent: with LedgerAction and LedgerAt, it
// makes a Line a spec.LedgerRow.
func (l Line) LedgerAgent() string { return l.Agent }

// LedgerAction is the line's action.
func (l Line) LedgerAction() string { return l.Action }

// LedgerAt is when the line was written.
func (l Line) LedgerAt() time.Time { return l.At }
