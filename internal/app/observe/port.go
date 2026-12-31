package observe

import (
	"context"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Port is this package's gathering and derivation as one value, for the
// wiring to hand a reader that does not import observe: view/read's
// Observer. Each method is the function of the same name.
type Port struct{}

// Candidates is the package's Candidates.
func (Port) Candidates(ctx context.Context, read observed.BindingReader, d paths.Dirs, project string, members []observed.Member) ([]contract.Candidate, map[string]error) {
	return Candidates(ctx, read, d, project, members)
}

// Match is the package's Match.
func (Port) Match(reads []spec.SessionRead, cands []contract.Candidate) observed.Project {
	return Match(reads, cands)
}

// Derive is the package's Derive.
func (Port) Derive(a observed.Agent, p observed.Project, alive spec.Liveness) observed.Answer {
	return Derive(a, p, alive)
}

// ByPane is the package's ByPane.
func (Port) ByPane(d contract.Derived, started time.Time, row func() observed.PaneRow) contract.Derived {
	return ByPane(d, started, row)
}

// Others is the package's Others.
func (Port) Others(reads []spec.SessionRead, alive func(spec.SessionRead) spec.Tri) []observed.Other {
	return Others(reads, alive)
}

// HookOf is the package's HookOf.
func (Port) HookOf(hooks map[string]*contract.HookReading, rds []spec.SessionRead) *contract.HookReading {
	return HookOf(hooks, rds)
}

// SessionsOf is the package's SessionsOf.
func (Port) SessionsOf(found map[string][]spec.SessionRead) []string { return SessionsOf(found) }

// RowHooks is the package's RowHooks.
func (Port) RowHooks(ctx context.Context, rows observed.HookRows, since time.Time, sessions []string) (map[string]*contract.HookReading, error) {
	return RowHooks(ctx, rows, since, sessions)
}

// RowHooksAt is the package's RowHooksAt.
func (Port) RowHooksAt(ctx context.Context, rows observed.HookRows, q observed.AtQuery) (map[string]*contract.HookReading, error) {
	return RowHooksAt(ctx, rows, q)
}

// ByHold is the package's ByHold.
func (Port) ByHold(d contract.Derived, gone bool, held func() (reason string, ok bool)) contract.Derived {
	return ByHold(d, gone, held)
}
