package cmd

// rename: one agent under another name, after it has stood down (R3). Its
// roster line, the references to it, its agents/<name>.* files, its state
// folder and its worktree follow. Its branch stays, as do the branches of
// its open pull requests. --dry-run says it and changes nothing (R1).

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/edit"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// RenameOptions are rename's arguments.
type RenameOptions struct {
	File     string
	Old, New string
}

// Rename calls o.Old o.New once it has stood down.
func Rename(o RenameOptions) int {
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
	a, ok := f.Agent(o.Old)
	if !ok {
		msg := fmt.Sprintf("%s is not an agent in %s", o.Old, t.Formation.Name())
		if s := nearest.Name(o.Old, t.Agents()); s != "" {
			msg += ". Did you mean " + s + "?"
		}
		return ending.As(ending.Usage, ui.Die("%s", msg))
	}
	switch {
	case !a.Entry():
		return ending.As(ending.Usage, ui.Die("%s is an [[agent]] block, and rename edits [agents] lines: write it as an [agents] line first", a.Name))
	case !agentName.MatchString(o.New):
		return ending.As(ending.Usage, ui.Die("%s is not a name: lowercase letters, digits and hyphens, starting with a letter, 40 at most", o.New))
	case o.New == a.Name:
		return ending.As(ending.Usage, ui.Die("%s is called that already", a.Name))
	}
	if _, taken := f.Agent(o.New); taken {
		return ending.As(ending.Usage, ui.Die("%s is an agent in %s already", o.New, t.Formation.Name()))
	}

	ctx := context.Background()
	tg := target(rootCtx(), d, f, a)
	s := Life.Settled(ctx, tg)
	if s.Running {
		return ending.As(ending.Refused, ui.End(ui.Refused(a.Name+" is running: stand it down first ("+names.Expand(names.Tool+" {stop} "+a.Name+"")+"), then rename it").Because(reasons.CauseAgentsRunning)))
	}
	if code := settledOrRefuse(a.Name, s); code != 0 {
		return code
	}

	src, err := os.ReadFile(o.File)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s: %v", ui.Name(o.File), err))
	}
	next, err := edit.RenameAgent(src, a.Name, o.New)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err))
	}
	// Not loadNext: the agents/ files still carry the old name until they
	// move, and the tree rejects a file for an agent the roster lacks.
	if _, err := rostertree.ParseRoster(o.File, next); err != nil {
		return ending.As(ending.Failed, ui.Die("%s as it would be does not pass check: %v", ui.Name(o.File), err))
	}

	rp, code := renamePlanFor(t, a, o.New, tg)
	if code != 0 {
		return code
	}
	if rp.moveTree && s.Beside != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused(a.Name+" keeps its name, and its folder stays where it is: "+s.Beside)))
	}
	files, oldState, newState, haveState, oldDir, newDir, moveTree := rp.files, rp.oldState, rp.newState, rp.haveState, rp.oldDir, rp.newDir, rp.moveTree

	con.Change("rename %s to %s in %s  %s", a.Name, o.New, t.Formation.Name(), edit.EntryText(next, o.New))
	for _, c := range namedBy(f, a.Name) {
		con.Change("point %s at %s in %s", c, o.New, t.Formation.Name())
	}
	for _, m := range files {
		con.Change("move %s to %s", formation.AgentsDir+"/"+filepath.Base(m[0]), formation.AgentsDir+"/"+filepath.Base(m[1]))
	}
	if haveState {
		con.Change("move its state folder %s to %s, its session kept", ui.Name(oldState), ui.Name(newState))
	}
	if moveTree {
		con.Change("move its worktree %s to %s  (git worktree move)", ui.Name(oldDir), ui.Name(newDir))
		con.Info("its branch stays as it is, and so do the branches of its open pull requests; new work is on skein/%s", o.New)
	}
	if con.DryRun() {
		return dryRan("nothing written")
	}

	// The roster goes last: until it does, every step above can be undone by
	// hand, and the old name is still the agent.
	if moveTree {
		if err := gitread.WorktreeMove(ctx, oldDir, newDir); err != nil {
			return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s keeps its name, nothing moved: %v", a.Name, err))))
		}
	}
	for _, m := range files {
		if err := os.Rename(m[0], m[1]); err != nil { //nolint:forbidigo // a move, not a write: go-files has none (ruled kept)
			return ui.Die("could not move %s: %v (the worktree is already at %s)", ui.Name(m[0]), err, ui.Name(newDir))
		}
	}
	if haveState {
		if err := lifecycle.RenameAgent(rootCtx(), d, f.Project, a.Name, o.New); err != nil {
			return ui.Die("could not move %s: %v", ui.Name(oldState), err)
		}
	}
	if err := edit.Save(o.File, next); err != nil {
		return ui.Die("could not write %s: %v", ui.Name(o.File), err)
	}
	return ui.End(ui.Done(fmt.Sprintf("%s is now %s", a.Name, o.New)))
}

// A renamePlan is what moves besides the roster's line.
type renamePlan struct {
	files              [][2]string // agents/ files, from and to
	oldState, newState string
	haveState          bool
	oldDir, newDir     string
	moveTree           bool
}

// renamePlanFor reads what a's rename moves and refuses what it would write
// over. An explicit dir is the person's folder, and stays where it is.
func renamePlanFor(t *roster.Tree, a formation.Agent, newName string, tg Target) (renamePlan, int) {
	f := t.Formation
	var rp renamePlan
	for _, ext := range []string{".toml", ".md"} {
		from := filepath.Join(t.Dir(), formation.AgentsDir, a.Name+ext)
		to := filepath.Join(t.Dir(), formation.AgentsDir, newName+ext)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		if pathExists(to) {
			return rp, ending.As(ending.Usage, ui.Die("%s is there already, and rename would write over it", formation.AgentsDir+"/"+newName+ext))
		}
		rp.files = append(rp.files, [2]string{from, to})
	}
	oldState, _ := t.Dirs().Agent(f.Project, a.Name) //nolint:errcheck // no folder's path is no folder to move, as on main (the line only takes the run's Dirs)
	newState, err := t.Dirs().Agent(f.Project, newName)
	if err != nil {
		return rp, ending.As(ending.Usage, ui.Die("%v", err))
	}
	rp.oldState, rp.newState = oldState, newState
	rp.haveState = pathExists(rp.oldState)
	if rp.haveState && pathExists(rp.newState) {
		return rp, ending.As(ending.Usage, ui.Die("%s is there already", ui.Name(rp.newState)))
	}
	rp.oldDir = tg.Dir
	if a.Dir == "" {
		na := a
		na.Name = newName
		rp.newDir, _ = f.AgentDir(t.Dirs(), na) //nolint:errcheck // no folder is the rename's empty newDir, as on main (the line only takes the run's Dirs)
	}
	rp.moveTree = rp.newDir != "" && pathExists(rp.oldDir)
	if rp.moveTree && pathExists(rp.newDir) {
		return rp, ending.As(ending.Usage, ui.Die("%s is there already", ui.Name(rp.newDir)))
	}
	return rp, 0
}

// namedBy are the lines that name old: an agent's reports_to, a team's lead.
func namedBy(f *formation.Formation, old string) []string {
	var out []string
	for _, b := range f.Agents {
		if b.ReportsTo == old {
			out = append(out, b.Name+"'s reports_to")
		}
	}
	for name, tm := range f.Teams {
		if tm.Lead == old {
			out = append(out, "[teams."+name+"]'s lead")
		}
	}
	return out
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
