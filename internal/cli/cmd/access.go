package cmd

// What a roster needs of the machine's logins, as one finding that doctor
// prints and a start refuses with (the operator, 28 Oct 2026: "doctor
// complains, the start refuses, nobody is asked for a step"). The findings are
// app/logins'; this is what doctor and the plan print of them, and the readings
// the commands are handed.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/logins"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// readAccess reads whether git reaches repo at its URL: gitread's, or a test's.
var readAccess = gitread.LsRemote

// DoctorFinding is one finding of doctor --json (logins.Finding).
type DoctorFinding = logins.Finding

// rosterAccess is git's access to the roster at file, then the login of each home of
// homes its agents start in, by placed: none read where there is no
// roster, or it does not load, which placeRoster says.
func rosterAccess(ctx context.Context, d paths.Dirs, file string, homes []logins.Home, placed []DoctorHome) (int, []DoctorFinding) {
	if file == "" {
		return 0, []DoctorFinding{}
	}
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return 0, []DoctorFinding{}
	}
	t, err := config.Load(config.Paths{Roster: file, Machine: mp, Dirs: d})
	if err != nil || t.Formation == nil {
		return 0, []DoctorFinding{}
	}
	f, agents := logins.Roster{Project: t.Formation.Project}, map[string][]string{}
	for _, a := range t.Formation.Agents {
		f.Agents = append(f.Agents, logins.Agent{Name: a.Name, Repo: a.Repo})
	}
	for _, d := range placed {
		agents[d.Label] = d.Agents
	}
	n, out := doctor.Repos(ctx, f, readAccess, cloneURL)
	return n, append(out, doctor.Homes(f, ReadLogin, homes, agents)...)
}

// printAccess is doctor's lines for the logins: each finding under its
// check, in the words the plan blocks a start with, and whom it holds back.
func printAccess(r DoctorReport) {
	if r.Access.Repos > 0 && !slices.ContainsFunc(r.Access.Findings, func(f DoctorFinding) bool { return f.Check == access.Git }) {
		con.Log("%s %s", con.Column(access.Git, 14), con.Note(fmt.Sprintf("%d of %d roster repos reached (ls-remote, the machine's login)", r.Access.Repos, r.Access.Repos)))
	}
	for _, f := range r.Access.Findings {
		con.Log("%s %s", con.Column(f.Check, 14), con.Bad(strings.TrimPrefix(f.Line, f.Check+": "))+"; fix: "+f.Fix)
		if f.BlocksLine != "" {
			con.Info("%s %s", con.Column("", 14), f.BlocksLine)
		}
	}
}

// ReadLogin reads whether a config home is logged in: the runtime's, which
// cmd/skein wires, or a test's. nil reads none.
var ReadLogin logins.Login

// signedIn blocks each start whose home the runtime is not signed in to,
// with the line doctor prints for that home, ahead of its folder's steps:
// a session started there would wait at the runtime's sign-in, which is a
// person's (R6). Each home is read once.
func signedIn(fl *crew, p *plan.Plan) {
	homes, lines := map[string]logins.Home{}, doctor.NewLines(ReadLogin)
	for _, h := range fl.homes {
		homes[h.Label] = logins.Home{Label: h.Label, Dir: h.Dir, Default: h.Default}
	}
	for i, act := range p.Actions {
		if h, ok := homes[act.Home]; ok && act.Starts() {
			if line, id := lines.Of(h); line != "" {
				p.Actions[i].Do, p.Actions[i].Reason, p.Actions[i].Code, p.Actions[i].Dispatch, p.Actions[i].Finding = plan.Blocked, line, doctor.Blocked(), false, id
			}
		}
	}
}
