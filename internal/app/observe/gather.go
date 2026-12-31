package observe

import (
	"context"
	"errors"
	"slices"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// errNoReader is why a source nobody handed in is unread.
var errNoReader = errors.New("no reader")

// A Roster is the fleet Gather gathers: its members, and the folders and
// project their bindings are kept under.
type Roster struct {
	Dirs    paths.Dirs
	Project string
	Members []observed.Member
}

// A Gathered is one fleet's agents as its sources had them. Each error is
// why a whole source was not read: what it would have said is then unread on
// every agent, never none (R5).
type Gathered struct {
	Observation
	// SessionsUnread is each home or source of sessions not read.
	SessionsUnread []string
	// Agents are what was gathered of each member, by name, for Derive to
	// take beside Project. A binding not read is on its own agent.
	Agents map[string]observed.Agent
	// Project is the sessions as matched, those no member has among them.
	Project observed.Project
	// Candidates are the members as the sessions were matched to them, in
	// the roster's order.
	Candidates []contract.Candidate

	LedgerErr, StoppedErr, HooksErr error
}

// Gather reads s once for the whole of r and gives each member what was read
// of it. HasTurn and Queued are no source's here, and are left as unread.
func Gather(ctx context.Context, s Sources, r Roster) Gathered {
	var g Gathered
	g.Observation, g.SessionsUnread = Machine(ctx, s)
	binding := s.Binding
	if binding == nil {
		binding = func(context.Context, paths.Dirs, string, string) (spec.Binding, error) {
			return spec.Binding{}, errNoReader
		}
	}
	cands, unbound := Candidates(ctx, binding, r.Dirs, r.Project, r.Members)
	g.Candidates = cands
	alive := func(rd spec.SessionRead) spec.Tri { return Alive(rd, s.Alive) }
	g.Project = Match(g.Reads, cands).Living(alive)

	ended, err := ask(ctx, s.Ledger)
	g.LedgerErr = err
	stopped, err := ask(ctx, s.Stopped)
	g.StoppedErr = err
	var hooks map[string]*contract.HookReading
	if g.HooksErr = errNoReader; s.Hooks != nil {
		hooks, g.HooksErr = s.Hooks(ctx, g.Project.Found)
	}

	nobodys, worksIn := map[string]bool{}, map[string]int{}
	for _, rd := range g.Project.Unmatched {
		if rd.Err == nil {
			nobodys[rd.Record.SessionID] = true
		}
	}
	for _, c := range cands {
		worksIn[c.Dir]++
	}
	g.Agents = make(map[string]observed.Agent, len(cands))
	for _, c := range cands {
		mine := g.Project.Found[c.Agent]
		a := observed.Agent{Binding: c.Binding, BindingErr: unbound[c.Agent], Records: mine, Held: stopped[c.Agent],
			LedgerRead: g.LedgerErr == nil, LedgerErr: g.LedgerErr, Hook: HookOf(hooks, mine)}
		if a.LedgerRead {
			a.Ran, a.Clean = ended(c.Agent)
		}
		if len(mine) == 1 {
			a.Alive = alive(mine[0])
		}
		if s.Untrusted != nil {
			a.Untrusted = func() string { return s.Untrusted(c.Dir) }
		}
		if s.Transcripts != nil && c.Dir != "" && len(mine) == 0 && a.Binding == nil && a.BindingErr == nil && a.Ran != spec.Yes {
			sessions, err := s.Transcripts(ctx, c.Dir)
			sessions = slices.DeleteFunc(sessions, func(id string) bool { return nobodys[id] })
			a.Listed(observed.Listing{Sessions: len(sessions), Err: err, Shared: worksIn[c.Dir] > 1})
		}
		g.Agents[c.Agent] = a
	}
	return g
}

// ask is what source says, or errNoReader for none.
func ask[T any](ctx context.Context, source func(context.Context) (T, error)) (T, error) {
	if source == nil {
		var none T
		return none, errNoReader
	}
	return source(ctx)
}
