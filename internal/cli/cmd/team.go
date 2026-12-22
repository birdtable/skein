package cmd

// team, promote: every agent on no team becomes a team under a new lead of
// skein's starter kind lead, each keeping its name, its worktree and its
// session. A dry run until --apply (R1).

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/roster/edit"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// TeamOptions are team's arguments and flags.
type TeamOptions struct {
	File string
	Team string
	// Lead is the new lead's name, "" for lead.
	Lead string
	// Share is the team's share of the cap, 0 for 1.0.
	Share float64
	// Cap is the project's new cap, 0 to leave it as it is. A new cap
	// changes every agent's config: a restart, as a resume.
	Cap int
}

// leadKind is the starter kind a promoted team's lead is.
const leadKind = "lead"

// Team makes the agents on no team a team called o.Team under a new lead.
func Team(o TeamOptions) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	restart := restarter{dirs: d}.restart
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	f := t.Formation
	if o.Lead == "" {
		o.Lead = leadKind
	}
	if o.Share == 0 {
		o.Share = 1.0
	}
	members, why := teamRefusal(t, o)
	if why != "" {
		return ending.As(ending.Usage, ui.Die("%s", why))
	}
	src, err := os.ReadFile(o.File)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s: %v", ui.Name(o.File), err))
	}
	next, err := edit.AddTeam(src, o.Team, o.Share, o.Lead)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err))
	}
	next = insertEntry(next, entryLine(AddOptions{Name: o.Lead, Kind: leadKind, Team: o.Team}, "", members[0].Repo))
	for _, m := range members {
		set := map[string]string{"team": o.Team}
		if m.Parent() == formation.Operator {
			set["reports_to"] = o.Lead
		}
		if next, err = edit.SetEntry(next, m.Name, set); err != nil {
			return ending.As(ending.Usage, ui.Die("%s", err))
		}
	}
	if o.Cap > 0 && o.Cap != f.Cap {
		if next, err = edit.SetTop(next, "cap", strconv.Itoa(o.Cap)); err != nil {
			return ending.As(ending.Usage, ui.Die("%s", err))
		}
	}
	after, code := loadNext(d, o.File, next)
	if after == nil {
		return code
	}
	kindFile := kindFileFor(t, leadKind)

	con.Change("add [teams.%s] to %s  share = %s, lead = %q", o.Team, t.Formation.Name(), edit.ShareText(o.Share), o.Lead)
	con.Change("add %s to %s  %s", o.Lead, t.Formation.Name(), edit.EntryText(next, o.Lead))
	planKindFile(kindFile, leadKind)
	for _, m := range members {
		con.Change("set %s's team in %s  %s", m.Name, t.Formation.Name(), edit.EntryText(next, m.Name))
	}
	if after.Formation.Cap != f.Cap {
		con.Change("set cap in %s  %d → %d", t.Formation.Name(), f.Cap, after.Formation.Cap)
	}
	moves := keeps(d, t, after, members)
	for _, w := range restartWrites(d, o.File, moves) {
		con.Info("%s", con.Attn("warning: "+w))
	}
	if n := len(after.Formation.Agents); n > after.Formation.Cap {
		ui.Warn("%d agents and cap %d in %s: the rest wait their turn, or raise the cap with --cap %d", n, after.Formation.Cap, t.Formation.Name(), n)
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(teamLine(o)+" --apply")))
	}
	if code := writeKindFile(kindFile, leadKind); code != 0 {
		return code
	}
	if err := write.File(o.File, next, write.KeepMode()); err != nil {
		return ui.Die("could not write %s: %v", ui.Name(o.File), err)
	}
	if why := restart(context.Background(), after.Formation, moves); why != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("wrote "+t.Formation.Name()+", and "+why)))
	}
	return ui.End(ui.Done(fmt.Sprintf("%s is a team of %d under %s; %s grows it", o.Team, len(members)+1, o.Lead,
		names.Expand(names.Tool+" {add} <name> --kind builder --team "+o.Team+" --apply"))))
}

// teamRefusal is the agents that become the team, or why there are none.
func teamRefusal(t *config.Tree, o TeamOptions) ([]formation.Agent, string) {
	f := t.Formation
	switch {
	case !agentName.MatchString(o.Team):
		return nil, fmt.Sprintf("%q is not a team's name: lower case letters, digits and -", o.Team)
	case o.Share <= 0 || o.Share > 1:
		return nil, fmt.Sprintf("--share %v is not above 0 and at most 1", o.Share)
	case o.Cap < 0:
		return nil, fmt.Sprintf("--cap %d: a cap is at least 1", o.Cap)
	}
	if _, ok := f.Teams[o.Team]; ok {
		return nil, fmt.Sprintf("[teams.%s] is in %s already: %s adds an agent to it", o.Team, t.Formation.Name(),
			names.Expand(names.Tool+" {add} <name> --kind <kind> --team "+o.Team))
	}
	if why := addRefusal(t, AddOptions{Name: o.Lead, Kind: leadKind}); why != "" {
		if strings.HasSuffix(why, "is in the roster already") {
			why += ": --lead names the new lead, who is not in the roster yet"
		}
		return nil, why
	}
	var members []formation.Agent
	for _, a := range f.Agents {
		if a.Team != "" {
			continue
		}
		if !a.Entry() {
			return nil, fmt.Sprintf("%s is an [[agent]] block, and team edits [agents] lines: write it as an [agents] line first", a.Name)
		}
		members = append(members, a)
	}
	if len(members) == 0 {
		return nil, "every agent is on a team already, so there is nobody to promote"
	}
	if len(members)+1 > formation.MaxTeam {
		return nil, fmt.Sprintf("%d agents and a lead is a team of %d, and past %d a team wants a second lead", len(members), len(members)+1, formation.MaxTeam)
	}
	return members, ""
}

// teamLine is the command line that applies o.
func teamLine(o TeamOptions) string {
	s := names.Expand(names.Tool + " {team} " + o.Team)
	if o.Lead != leadKind {
		s += " --lead " + o.Lead
	}
	if o.Share != 1.0 {
		s += " --share " + strconv.FormatFloat(o.Share, 'f', -1, 64)
	}
	if o.Cap > 0 {
		s += " --cap " + strconv.Itoa(o.Cap)
	}
	return s
}

// loadNext is the tree as it would be with next for its roster.
func loadNext(d paths.Dirs, file string, next []byte) (*config.Tree, int) {
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("could not tell where machine.toml is: %v", err))
	}
	t, err := config.Load(config.Paths{Roster: file, Machine: mp, Source: next, Dirs: d})
	if err != nil {
		// Every edit is skein's, so a roster it breaks is a bug, not the person's.
		return nil, ending.As(ending.Failed, ui.Die("%s as it would be does not pass check: %v", ui.Name(file), err))
	}
	return t, 0
}

// A move is one agent whose config changes, and what that takes: a restart, or a resume.
type move struct {
	agent   formation.Agent
	applies string
}

// keeps says, for each member and each agent whose config changes, what it
// keeps and what its change takes, and returns the agents that restart.
func keeps(d paths.Dirs, before, after *config.Tree, members []formation.Agent) []move {
	var out []move
	for _, a := range before.Formation.Agents {
		member := false
		for _, m := range members {
			member = member || m.Name == a.Name
		}
		old, err1 := before.Resolve(a.Name)
		now, err2 := after.Resolve(a.Name)
		if err1 != nil || err2 != nil {
			continue
		}
		changes := config.Diff(old, now)
		if len(changes) == 0 {
			if member {
				dir, _ := before.Formation.AgentDir(d, a) //nolint:errcheck // no folder is no folder to name, as on main (the line only takes the run's Dirs)
				con.Info("%s keeps its name, its worktree %s and %s: config %s unchanged, so nothing restarts",
					a.Name, ui.Name(dir), sessionLine(d, before.Formation, a.Name), now.Hash)
			}
			continue
		}
		what := make([]string, len(changes))
		for i, c := range changes {
			what[i] = fmt.Sprintf("%s %s → %s", c.Field, cmp.Or(c.Old, "unset"), cmp.Or(c.New, "unset"))
		}
		applies := worst(changes)
		con.Info("%s's config %s → %s (%s): %s, and it keeps %s", a.Name, old.Hash, now.Hash, strings.Join(what, "; "), applies, sessionLine(d, before.Formation, a.Name))
		if applies != config.NextCompaction {
			out = append(out, move{agent: a, applies: applies})
		}
	}
	return out
}

// worst is what the changes take together: the most a restart costs.
func worst(changes []config.Change) string {
	out := config.NextCompaction
	for _, c := range changes {
		switch c.Applies {
		case config.RestartFresh:
			return config.RestartFresh
		case config.RestartResume, config.RestartAccount:
			// a new account restarts as a resume, and the resume rule decides
			// whether the conversation crosses
			out = config.RestartResume
		}
	}
	return out
}

// A restarter restarts the agents a roster move moved, over the folders its
// command read at its start.
type restarter struct{ dirs paths.Dirs }

// restart stands down and starts again each running agent of moves, after
// the roster is written, and says what it could not do, "" for nothing. One
// that does not run takes its new config at its next start.
func (r restarter) restart(ctx context.Context, f *formation.Formation, moves []move) string {
	var refused []string
	for _, m := range moves {
		a, _ := f.Agent(m.agent.Name)
		tg := target(ctx, r.dirs, f, a)
		s := Life.Settled(ctx, tg)
		switch {
		case s.Unread != "":
			refused = append(refused, fmt.Sprintf("%s was not restarted: %s", a.Name, s.Unread))
			continue
		case !s.Running:
			con.Info("%s does not run, so its next start takes the new config", a.Name)
			continue
		}
		if err := Life.StandDown(ctx, tg); err != nil {
			refused = append(refused, fmt.Sprintf("%s could not stand down, so it runs its old config: %v", a.Name, err))
			continue
		}
		if s := Life.Settled(ctx, tg); len(s.Unsaved) > 0 || s.Running || s.Unread != "" {
			refused = append(refused, fmt.Sprintf("%s stood down and is not settled: %s", a.Name, settleText(s)))
			continue
		}
		con.Change("stop %s  stood down clean (R3)", a.Name)
		if err := Life.Start(ctx, tg, m.applies == config.RestartResume); err != nil {
			refused = append(refused, fmt.Sprintf("%s stood down and did not start again: %v", a.Name, err))
			continue
		}
		con.Change("start %s  %s", a.Name, m.applies)
	}
	if len(refused) == 0 {
		return ""
	}
	return strings.Join(refused, "; ") + ". " + names.Expand(names.Tool+" {config} diff <agent>") + " says who runs an old config"
}

// restartWrites are the writes in a config home each of moves' restarts
// makes before its start, for the plan to name first (R1): the
// restart of an agent that runs places its start as start does, so its
// --apply trusts its folder and accepts its mode where the home has not.
// A roster that can't be read names none; the restart says what it could
// not do.
func restartWrites(d paths.Dirs, file string, moves []move) []string {
	if len(moves) == 0 {
		return nil
	}
	fl, _, err := openFleetQuiet(context.Background(), d, file) //nolint:forbidigo // a command a person runs, which has no context of its own
	if err != nil {
		return nil
	}
	ctx := context.Background()
	fl.read(ctx)
	p := plan.Plan{Project: fl.Roster.Project}
	pins := map[string]string{}
	for _, a := range fl.Agents {
		pins[a.Name] = a.Effective.Account
	}
	for _, m := range moves {
		act := plan.Action{Do: plan.Start, Agent: m.agent.Name}
		act.Acct, act.AcctErr = fl.World.Pick(pins[m.agent.Name])
		p.Actions = append(p.Actions, act)
	}
	place(ctx, fl, &p)
	return fl.homeWrites(ctx, p)
}

// settleText is a Settle as a refusal says it.
func settleText(s Settle) string {
	var out []string
	if s.Running {
		out = append(out, "it still runs")
	}
	out = append(out, s.Unsaved...)
	if s.Unread != "" {
		out = append(out, s.Unread)
	}
	return strings.Join(out, "; ")
}
