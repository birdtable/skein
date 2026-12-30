package cmd

// remove, downsize: one agent out of the roster, after its stand-down (R3),
// and a team left with fewer than two agents back to solo, since a team of
// one is no team. It shows what goes, then asks. The workspace a launcher made
// for it is archived, its folder in skein's state is pruned as
// an orphan's, unless it holds unsaved work, and the worktree skein
// added for it is removed once it stood down clean and pushed (R3);
// any other folder, and its agents/<name>.*, stay, and are named.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/edit"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// RemoveOptions are remove's arguments.
type RemoveOptions struct {
	File string
	Name string
}

// A shrink is what taking one agent out does to its team.
type shrink struct {
	// collapse is a team left with fewer than two agents: its table goes,
	// and stay leaves it.
	collapse bool
	stay     []roster.Agent
}

// Remove takes o.Name out of the roster once it has stood down.
func Remove(o RemoveOptions) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	f := t.Formation
	ui.Fleet.Store(f.Project)
	a, ok := f.Agent(o.Name)
	if !ok {
		msg := fmt.Sprintf("%s is not an agent in %s", o.Name, t.Formation.Name())
		if s := nearest.Name(o.Name, t.Agents()); s != "" {
			msg += ". Did you mean " + s + "?"
		}
		return ending.As(ending.Usage, ui.Die("%s", msg))
	}
	sh, why := removeRefusal(f, a)
	if why != "" {
		return ending.As(ending.Usage, ui.Die("%s", why))
	}
	ctx := context.Background()
	tg := target(rootCtx(), d, f, a)
	s := Life.Settled(ctx, tg)
	if code := removableOrRefuse(a.Name, s); code != 0 {
		return code
	}
	src, err := os.ReadFile(o.File)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s: %v", ui.Name(o.File), err))
	}
	next, err := shrunk(src, f, a, sh)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err))
	}
	after, code := loadNext(d, o.File, next)
	if after == nil {
		return code
	}

	if s.Running {
		con.Change("stop %s  through its stand-down first: its work committed and pushed, or it stays (R3)", a.Name)
	}
	con.Change("remove %s from %s  %s", a.Name, t.Formation.Name(), edit.EntryText(src, a.Name))
	if sh.collapse {
		con.Change("remove [teams.%s] from %s  fewer than two agents are no team, and a team of one has no lead", a.Team, t.Formation.Name())
		for _, b := range sh.stay {
			con.Change("set %s's team in %s  %s", b.Name, t.Formation.Name(), edit.EntryText(next, b.Name))
		}
	}
	keeps(d, t, after, sh.stay)
	gone := removedOrphans(ctx, d, t, after, a.Name)
	for _, o := range gone {
		if o.Live && s.Running {
			con.Change("archive %s  the %s workspace of %s, once it has stood down", o.Name, o.Launcher, a.Name)
			continue
		}
		planOrphan(o)
	}
	launchers, lerr := projectLaunchers(d, t)
	planRetireOf(ctx, tg, launchers, lerr, s.Running)
	if left := leftBehind(t, tg); len(left) > 0 {
		con.Info("left as they are, for a person to delete when nothing needs them: %s", strings.Join(left, "; "))
	}
	deps := pruneDeps(d, prune.Deps{Project: f.Project, Home: f.Home, Roster: f.Path()}, machineOf(t.Machine).ScratchAfter(), statusRead{dirs: d}.sessionAlive(f), declaredIn(t))
	if con.DryRun() {
		pruneSaid(a.Name, false)(prune.ForRemoved(ctx, a.Name, deps))
		return dryRan("nothing written")
	}
	if s.Running {
		tg.Hold = true
		if err := Life.StandDown(ctx, tg); err != nil {
			return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s could not stand down, so it runs on and stays in the roster: %v", a.Name, err))))
		}
		if code := removableOrRefuse(a.Name, Life.Settled(ctx, tg)); code != 0 {
			return code
		}
	}
	if err := edit.Save(o.File, next); err != nil {
		return ui.Die("could not write %s: %v", ui.Name(o.File), err)
	}
	clearAccountBy(ctx, d, f.Project, a.Name)
	// A stand-down's close has retired its workspace already; an agent that
	// was not running still has one.
	if lerr == nil {
		for _, why := range archiveOrphans(ctx, launchers, f.Project, removedOrphans(ctx, d, t, after, a.Name)) {
			con.Info("%s", con.Attn(why))
		}
		retire(ctx, tg, launchers)
	}
	pruneSaid(a.Name, true)(prune.ForRemoved(ctx, a.Name, deps))
	what := fmt.Sprintf("removed %s; %s left in the roster", a.Name, plural(len(after.Formation.Agents), "agent is", "agents are"))
	if sh.collapse && len(sh.stay) == 1 {
		what += ", and " + sh.stay[0].Name + " is solo again"
	}
	return ui.End(ui.Done(what))
}

// removedOrphans are what t's launchers made for agent, once after, the
// roster without it, no longer declares it. One that can't be read is said
// and none is archived.
func removedOrphans(ctx context.Context, d paths.Dirs, t, after *roster.Tree, agent string) []spec.Orphan {
	found, _, err := orphansOf(ctx, d, t, declaredIn(after))
	if err != nil {
		con.Info("%s", con.Attn(fmt.Sprintf("%s's workspace could not be read, so it is left: %v", agent, err)))
		return nil
	}
	return slices.DeleteFunc(found, func(o spec.Orphan) bool { return o.Agent != agent })
}

// removableOrRefuse is settledOrRefuse, and refuses too where a session that
// is not the agent's may work in its folder: remove deletes the folder's
// ignored files, and stands down only the agent's own session.
func removableOrRefuse(name string, s Settle) int {
	if s.Beside != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused(name+" stays in the roster, and its folder as it is: "+s.Beside)))
	}
	return settledOrRefuse(name, s)
}

// settledOrRefuse is 0 when s lets the agent go: nothing unsaved and
// nothing unread. A running agent is the stand-down's to settle.
func settledOrRefuse(name string, s Settle) int {
	switch {
	case s.Unread != "":
		return ending.As(ending.Failed, ui.Die("could not tell whether %s can stand down clean, so it stays (R5): %s", name, s.Unread))
	case len(s.Unsaved) > 0:
		for _, u := range s.Unsaved {
			con.Info("%s", u)
		}
		return ending.As(ending.Refused, ui.End(ui.Refused(name+" has work that is not saved, so it stays in the roster (R3)").Because(reasons.CauseUnsavedWork)))
	}
	return 0
}

// removeRefusal is what taking a out does to its team, or why it can't go.
func removeRefusal(f *roster.Formation, a roster.Agent) (shrink, string) {
	var sh shrink
	if !a.Entry() {
		return sh, fmt.Sprintf("%s is an [[agent]] block, and remove edits [agents] lines: write it as an [agents] line first", a.Name)
	}
	if a.Team != "" {
		for _, b := range f.Agents {
			if b.Team == a.Team && b.Name != a.Name {
				sh.stay = append(sh.stay, b)
			}
		}
		sh.collapse = len(sh.stay) < 2
		if !sh.collapse && f.Teams[a.Team].Lead == a.Name {
			return sh, fmt.Sprintf("%s is team %s's lead, and %d agents stay on it: make another of them [teams.%s]'s lead first",
				a.Name, a.Team, len(sh.stay), a.Team)
		}
	}
	if !sh.collapse {
		sh.stay = nil
	}
	if why := kidsRefusal(f, a, sh); why != "" {
		return sh, why
	}
	for _, b := range sh.stay {
		if !b.Entry() {
			return sh, fmt.Sprintf("%s would leave team %s, and is an [[agent]] block: write it as an [agents] line first", b.Name, a.Team)
		}
	}
	return sh, ""
}

// kidsRefusal is why a can't go while others report to it, "" where none
// does once its team is as sh leaves it.
func kidsRefusal(f *roster.Formation, a roster.Agent, sh shrink) string {
	var kids []string
	for _, b := range f.Agents {
		if b.ReportsTo != a.Name {
			continue
		}
		if sh.collapse && len(sh.stay) == 1 && sh.stay[0].Name == b.Name {
			continue // the one who stays leaves the team, and its lead with it
		}
		kids = append(kids, b.Name)
	}
	if len(kids) == 0 {
		return ""
	}
	verb, them := "report", "them"
	if len(kids) == 1 {
		verb, them = "reports", "it"
	}
	return fmt.Sprintf("%s %s to %s: give %s another reports_to first", strings.Join(kids, ", "), verb, a.Name, them)
}

// shrunk is src without a, and with its team gone when it collapses.
func shrunk(src []byte, f *roster.Formation, a roster.Agent, sh shrink) ([]byte, error) {
	next, err := edit.RemoveEntry(src, a.Name)
	if err != nil || !sh.collapse {
		return next, err
	}
	if next, err = edit.RemoveTeam(next, a.Team); err != nil {
		return nil, err
	}
	for _, b := range sh.stay {
		unset := []string{"team"}
		if b.ReportsTo == a.Name || (b.ReportsTo != "" && b.ReportsTo == f.Teams[a.Team].Lead) {
			unset = append(unset, "reports_to")
		}
		if next, err = edit.SetEntry(next, b.Name, nil, unset...); err != nil {
			return nil, err
		}
	}
	return next, nil
}

// leftBehind is what of t's agent remove leaves where it is: its own config
// files. Its worktree is retire's (remove_retire.go).
func leftBehind(tree *roster.Tree, t Target) []string {
	var out []string
	for _, ext := range []string{".toml", ".md"} {
		p := filepath.Join(tree.Dir(), roster.AgentsDir, t.Agent.Name+ext)
		if _, err := os.Stat(p); err == nil {
			out = append(out, roster.AgentsDir+"/"+t.Agent.Name+ext)
		}
	}
	kind := filepath.Join(tree.Dir(), roster.KindsDir, t.Agent.Role+".toml")
	if _, err := os.Stat(kind); err == nil && len(tree.Formation.Agents) > 0 && !slices.ContainsFunc(tree.Formation.Agents, func(b roster.Agent) bool {
		return b.Name != t.Agent.Name && b.Role == t.Agent.Role
	}) {
		out = append(out, roster.KindsDir+"/"+t.Agent.Role+".toml, which no agent is of now")
	}
	return out
}
