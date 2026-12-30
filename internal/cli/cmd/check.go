package cmd

// check, whether skein.toml holds and is one clean tree, and every file
// beside it: the machine's, each kind's and each agent's, with what has
// grown crowded, and what each [jobs] rule catches.

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/app/renamed"
	"github.com/birdtable/skein/internal/app/usage"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// CheckOptions are check's flags.
type CheckOptions struct {
	File string
}

// CheckWith checks every config file of the project and this machine, and
// says the roster's shape. Every problem, a missing roster too, is listed and
// ends failed; a crowded file is a warning, naming the file each value is in.
func CheckWith(ctx context.Context, d paths.Dirs, o CheckOptions) int {
	t, code := loadTree(d, o.File)
	if t == nil || budgetsRefused(usage.BudgetFindings(t), &code) {
		return ending.As(ending.Failed, code)
	}
	t = t.Once()
	f := t.Formation
	con.Log("%s  %s, %s, %s, depth %d", con.Good("ok"), plural(len(f.Agents), "agent", "agents"),
		plural(len(f.Teams), "team", "teams"), plural(len(t.Declared()), "kind", "kinds"), f.Depth(domainroster.Operator))
	for _, p := range f.RunLogs() {
		con.Log("run logs  %s:%s  %s", p.Repo, p.Folder(), readBy(p))
	}
	var warned []string
	for _, w := range append(t.Warnings(), plan.RoomWarnings(t)...) {
		warned = append(warned, w.String())
	}
	ui.Warns(warned)
	// the roster's standing against its origin: said, never a refusal
	switch line, unread := rosterBehind(ctx, d, f, f.Path(), false); {
	case unread != "":
		ui.Warn("%s", rosterUnread(unread))
	case line != "":
		ui.Warn("%s", line)
	}
	// A missing folder is a warning until setup runs. A roster setup
	// can't read is setup's to report.
	if dirs, err := missingAddDirs(t); err == nil {
		for _, d := range dirs {
			ui.Warn("add_dirs %s of %s is not there: %s prints the line that makes it", d.path, strings.Join(d.agents, ", "), names.Expand(names.Tool+" {init}"))
		}
	}
	checkMachine(t.Machine, func(a string) bool { _, ok := f.Agent(a); return ok })
	old := checkRenamed(d, f.Path())
	return cmp.Or(old, checkArmed(ctx, f.ClonesIn(d)))
}

// checkRenamed is check's red for the retired names in what the fleet's
// agents read, the roster's files and this machine's: each line printed with
// the name that replaces it, and failed for any.
func checkRenamed(d paths.Dirs, roster string) int {
	files, err := renamed.Files(roster)
	if err != nil {
		return ui.Die("could not read what the agents read, for the names 0.6 retires: %v", err)
	}
	for _, name := range []string{"machine.toml", "machine.md"} {
		p := filepath.Join(d.Config, name)
		if _, err := os.Stat(p); d.Config != "" && err == nil {
			files = append(files, p)
		}
	}
	found, err := renamed.Read(files)
	if err != nil {
		return ui.Die("could not read what the agents read, for the names 0.6 retires: %v", err)
	}
	lines := make([]string, 0, len(found))
	for _, f := range found {
		show := f.File
		if in, err := filepath.Rel(filepath.Dir(roster), f.File); err == nil && filepath.IsLocal(in) {
			show = in
		}
		lines = append(lines, fmt.Sprintf("%s:%d  %s", filepath.ToSlash(show), f.Line, f.Says()))
	}
	for _, l := range ui.Fold(lines) {
		con.Log("renamed  %s", l)
	}
	if len(found) > 0 {
		return ui.Die("%s of what the agents read type a name 0.6 retires, and each is refused: change them to the new names", plural(len(found), "line", "lines"))
	}
	return 0
}

// readBy is who reads a place's run logs: [runs] for the project, and
// the teams that name it.
func readBy(p domainroster.RunLog) string {
	var who []string
	if p.Project {
		who = append(who, "[runs]")
	}
	for _, t := range p.Teams {
		who = append(who, "team "+t)
	}
	return strings.Join(who, ", ")
}

// plural is n and its noun, one or many, the count with its commas (A-18).
func plural(n int, one, many string) string { return english.Plural(n, one, many) }
