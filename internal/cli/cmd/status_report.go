package cmd

import (
	"cmp"
	"errors"
	"slices"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// statusDrift is status's side of each question it and the view decide
// apart today (observe.Drift): each is a ticket.
var statusDrift = observe.Drift{BoundRuns: true, AdoptedDown: true, DeadUnlogged: true,
	Count: func(n int) string { return plural(n, "session record", "session records") }}

// A statusRead reads the status report over skein's folders dirs, which its
// command read once at its start.
type statusRead struct{ dirs paths.Dirs }

// report matches each record to its agent in this order, strongest first: the session id
// skein minted, the agent's binding, then its folder with links followed,
// the folder only for an agent nothing stronger matched.
// Never the folder's name, which two clones can share. A record no agent matches is listed under
// others and left alone (R2).
func (sr statusRead) report(f *formation.Formation, reads []spec.SessionRead) StatusReport {
	r := StatusReport{Schema: 1, Project: f.Project, Agents: []AgentStatus{}, Others: []OtherSession{}, dirs: sr.dirs}
	cands, unbound := candidates(sr.dirs, f)
	lines, _, ledgerErr := ledger.Read(sr.dirs, f.Project)
	held := stopHolds(sr.dirs, f.Project)
	p := observe.Match(reads, cands).Living(func(rd spec.SessionRead) spec.Tri { return observe.Alive(rd, liveness) })
	limits := contextLimits(sr.dirs, f)
	hooks := readHooks(sr.dirs, f.Project, p.Found)
	for _, a := range f.Agents {
		s := AgentStatus{Name: a.Name, Role: a.Role, Team: a.Team, ReportsTo: a.Parent(), Worktree: a.Worktree, ContextLimit: limits[a.Name]}
		mine, bound := p.Found[a.Name], boundTo(cands, a.Name)
		in := observe.Agent{Binding: bound, Records: mine, Held: held[a.Name], LedgerRead: ledgerErr == nil, Hook: observe.HookOf(hooks, mine),
			Untrusted: func() string { return untrusted(sr.dirs, dirOf(cands, a.Name)) }}
		if u := unbound[a.Name]; u != "" {
			in.BindingErr = errors.New(u)
		}
		if in.LedgerRead {
			in.Ran, in.Clean = ledger.Ended(lines, a.Name)
		}
		if len(mine) == 1 {
			in.Alive = observe.Alive(mine[0], liveness)
		}
		ans := observe.Derive(in, p, liveness, statusDrift)
		d := ans.Derived
		s.boundRuns, s.several, s.adoptedDown = ans.BoundRuns, ans.Several, ans.AdoptedDown
		if ans.Unended {
			s.started = lastStart(lines, a.Name)
		}
		if ans.AdoptedDown {
			d.Note = plan.AdoptedDown
		}
		if len(mine) == 1 && in.BindingErr == nil {
			rd := mine[0]
			s.PID, s.Session, s.Home, s.ID = rd.Record.PID, rd.Record.SessionID, rd.Home, rd.Record.ShortID
			if d.State == contract.Idle && rd.Err == nil {
				s.idleSince = rd.Record.Since()
			}
			s.Adopted = adoptedOutside(cands, a.Name, rd, d)
		}
		s.State, s.Why, s.Note, s.Source = string(d.State), d.Why, d.Note, d.Source
		s.markResumed(resumedNote(sr.dirs, f, reads, a.Name, dirOf(cands, a.Name)))
		s.Note = withHolders(s.Note, reads, s.Session, bound, s.PID)
		s.Note = lifecycle.WithHeld(lifecycle.WithRunningHeld(sr.dirs, sr.withOutside(s.Note, f.Project, a.Name, reads, s.Session, bound), f.Project, a.Name, d.State.Running(), fleetNow()), lifecycle.HeldFor(sr.dirs, f.Project, a.Name, fleetNow()))
		s.markAdopted()
		r.Agents = append(r.Agents, s)
	}
	r.Others, r.Elsewhere = others(sr.dirs, f, p.Unmatched)
	return r
}

// others are the running sessions no agent matched in f's folders, in pid
// order, and how many run elsewhere on the machine.
func others(d paths.Dirs, f *formation.Formation, unmatched []spec.SessionRead) ([]OtherSession, int) {
	out, elsewhere := []OtherSession{}, 0
	folders := projectFolders(d, f)
	for _, rd := range unmatched {
		o := OtherSession{PID: rd.PID(), Cwd: rd.Record.Cwd, Name: rd.Record.Name}
		alive := observe.Alive(rd, liveness)
		if alive == spec.No || (rd.Err == nil && rd.Record.PID <= 0 && rd.Record.BgState != "") {
			continue // a record its process outlived, or a finished background session: nothing runs
		}
		if rd.Err == nil && rd.Record.Cwd != "" && !slices.ContainsFunc(folders, func(dir string) bool { return state.Within(rd.Record.Cwd, dir) }) {
			elsewhere++ // another project's, or nobody's: not here
			continue
		}
		d := observe.Session(rd, alive)
		o.State, o.Why = string(d.State), d.Why
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b OtherSession) int { return cmp.Compare(a.PID, b.PID) })
	return out, elsewhere
}
