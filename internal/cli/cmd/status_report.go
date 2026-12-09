package cmd

import (
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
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

// report is f's agents as the Host reads them (statusread), as status prints them.
func (sr statusRead) report(f *formation.Formation, reads []spec.SessionRead) StatusReport {
	cands, unbound := candidates(sr.dirs, f)
	in := statusread.Input{Reads: reads, Candidates: cands, Unbound: unbound, Folders: projectFolders(sr.dirs, f),
		Held: stopHolds(sr.dirs, f.Project), Settings: runSettings(sr.dirs, f), Drift: statusDrift,
		Words:     statusread.Words{AdoptedDown: plan.AdoptedDown, GuardsOff: plan.GuardsOff, GuardsOn: plan.GuardsOn},
		Hooks:     readHooks,
		Untrusted: func(dir string) string { return untrusted(sr.dirs, dir) }}
	for _, a := range f.Agents {
		in.Members = append(in.Members, statusread.Member{Name: a.Name, Role: a.Role, Team: a.Team, ReportsTo: a.Parent(), Worktree: a.Worktree})
	}
	got := reader(sr.dirs, f.Project).Report(in)
	r := StatusReport{Schema: 1, Project: f.Project, Agents: []AgentStatus{}, Others: []OtherSession{}, Elsewhere: got.Elsewhere, dirs: sr.dirs, hooksUnread: got.HooksUnread}
	for _, a := range got.Agents {
		r.Agents = append(r.Agents, AgentStatus{Name: a.Name, Role: a.Role, Team: a.Team, ReportsTo: a.ReportsTo, Worktree: a.Worktree,
			State: a.State, Why: a.Why, Note: a.Note, Source: a.Source, Home: a.Home, ID: a.ID, PID: a.PID, Session: a.Session,
			agentRun: agentRun{ContextLimit: a.ContextLimit, Model: a.Model, Effort: a.Effort}, Adopted: a.Adopted, several: a.Several, boundRuns: a.BoundRuns, adoptedDown: a.AdoptedDown,
			idleSince: a.IdleSince, resumed: a.Resumed, started: a.Started})
	}
	for _, o := range got.Others {
		r.Others = append(r.Others, OtherSession(o))
	}
	return r
}
