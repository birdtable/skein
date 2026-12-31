package read

import (
	"context"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Observer is observe's gathering and derivation, which the view asks
// through its Config: each method is observe's function of the same name,
// and observe.Port answers them.
type Observer interface {
	// Candidates are members as records are matched to them: each one's
	// folder and binding, and the binding of each that could not be read.
	Candidates(ctx context.Context, read observed.BindingReader, d paths.Dirs, project string, members []observed.Member) ([]contract.Candidate, map[string]error)
	// Match is reads assigned to cands.
	Match(reads []spec.SessionRead, cands []contract.Candidate) observed.Project
	// Derive is a's state among p's records.
	Derive(a observed.Agent, p observed.Project, alive spec.Liveness) observed.Answer
	// ByPane is d as its agent's stored pane leaves it, of the unclosed run
	// begun at started, zero for none: row is asked only where the pane
	// alone can say the state.
	ByPane(d contract.Derived, started time.Time, row func() observed.PaneRow) contract.Derived
	// Others are reads as sessions no agent claims, those that run or may.
	Others(reads []spec.SessionRead, alive func(spec.SessionRead) spec.Tri) []observed.Other
	// HookOf is the reading of rds' one session in hooks, nil where there
	// is not exactly one.
	HookOf(hooks map[string]*contract.HookReading, rds []spec.SessionRead) *contract.HookReading
	// SessionsOf is every session id the records found hold.
	SessionsOf(found map[string][]spec.SessionRead) []string
	// RowHooks is each of sessions' last hook event in rows from since on.
	RowHooks(ctx context.Context, rows observed.HookRows, since time.Time, sessions []string) (map[string]*contract.HookReading, error)
	// RowHooksAt is each of q's agents' last hook event in rows by q.At.
	RowHooksAt(ctx context.Context, rows observed.HookRows, q observed.AtQuery) (map[string]*contract.HookReading, error)
	// ByHold is d, a state its pane was read for, as the hold on its agent's
	// next start leaves it: held is asked only of an agent that is down.
	ByHold(d contract.Derived, gone bool, held func() (reason string, ok bool)) contract.Derived
}
