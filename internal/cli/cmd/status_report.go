package cmd

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A statusRead reads the status report over skein's folders dirs, which its
// command read once at its start.
type statusRead struct {
	dirs paths.Dirs
	// ledger, when not nil, is the round's ledger, which the report reads
	// in place of asking again.
	ledger *ledger.Taken
	// of, when not empty, is the agents the report is of: the sessions are
	// still matched against every agent, so none is taken for another's.
	of []string
}

// hooks is readHooks of the sessions of the agents the report is of.
func (sr statusRead) hooks(d paths.Dirs, project string, found map[string][]spec.SessionRead) (map[string]*contract.HookReading, error) {
	if len(sr.of) > 0 {
		mine := make(map[string][]spec.SessionRead, len(sr.of))
		for _, name := range sr.of {
			mine[name] = found[name]
		}
		found = mine
	}
	return readHooks(d, project, found)
}

// report is f's agents as the Host reads them (statusread), as status prints them.
func (sr statusRead) report(ctx context.Context, f *roster.Formation, reads []spec.SessionRead) StatusReport {
	cands, unbound := candidates(ctx, sr.dirs, f)
	in := statusread.Input{Ledger: sr.ledger, Reads: reads, Candidates: cands, Unbound: unbound, Folders: projectFolders(sr.dirs, f),
		Held: stopHolds(ctx, sr.dirs, f.Project), Limits: contextLimits(sr.dirs, f), Drift: statusread.StatusDrift(),
		Words: statusread.Words{AdoptedDown: plan.AdoptedDown, GuardsOff: plan.GuardsOff, GuardsOn: plan.GuardsOn,
			Link: func(agent string, runs ledger.Runs, version, link string) string {
				return plan.LinkNote(f.Project, agent, plan.Runs(runs), version, link)
			}},
		Hooks:     sr.hooks,
		Untrusted: func(dir string) string { return untrusted(ctx, sr.dirs, dir) }}
	for _, a := range f.Agents {
		if len(sr.of) > 0 && !slices.Contains(sr.of, a.Name) {
			continue
		}
		in.Members = append(in.Members, statusread.Member{Name: a.Name, Role: a.Role, Team: a.Team, ReportsTo: a.Parent(), Worktree: a.Worktree})
	}
	got := reader(sr.dirs, f.Project).Report(ctx, in)
	r := StatusReport{Schema: 1, Project: f.Project, Agents: []AgentStatus{}, Others: []OtherSession{}, Elsewhere: got.Elsewhere, dirs: sr.dirs, hooksUnread: got.HooksUnread, cands: cands}
	for _, a := range got.Agents {
		r.Agents = append(r.Agents, AgentStatus{Name: a.Name, Role: a.Role, Team: a.Team, ReportsTo: a.ReportsTo, Worktree: a.Worktree,
			State: a.State, Why: a.Why, Note: a.Note, Source: a.Source, Home: a.Home, ID: a.ID, PID: a.PID, Session: a.Session,
			ContextLimit: a.ContextLimit, Model: a.Model, Effort: a.Effort, Adopted: a.Adopted, several: a.Several, boundRuns: a.BoundRuns, adoptedDown: a.AdoptedDown, noSession: a.NoSession, ledgerDown: a.LedgerDown,
			link: a.Link, idleSince: a.IdleSince, busy: a.Busy, resumed: a.Resumed, started: a.Started, says: a.Says})
	}
	for _, o := range got.Others {
		r.Others = append(r.Others, OtherSession(o))
	}
	return r
}
