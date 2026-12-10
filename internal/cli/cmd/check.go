package cmd

// check, whether skein.toml holds and is one clean tree, and every file
// beside it: the machine's, each kind's and each agent's, with what has
// grown crowded, and what each [jobs] rule catches.

import (
	"context"
	"fmt"
	"strings"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retain"
	"github.com/birdtable/skein/internal/machine"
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
	f := t.Formation
	con.Log("%s  %s, %s, %s, depth %d", con.Good("ok"), plural(len(f.Agents), "agent", "agents"),
		plural(len(f.Teams), "team", "teams"), plural(len(t.Declared()), "kind", "kinds"), f.Depth(formation.Operator))
	for _, p := range f.RunLogs() {
		con.Log("run logs  %s:%s  %s", p.Repo, p.Folder(), readBy(p))
	}
	for _, w := range append(t.Warnings(), plan.RoomWarnings(t)...) {
		ui.Warn("%s", w.String())
	}
	// the roster's standing against its origin: said, never a refusal
	switch line, unread := rosterBehind(ctx, f.Path(), false); {
	case unread != "":
		ui.Warn("%s", rosterUnread(unread))
	case line != "":
		ui.Warn("%s", line)
	}
	// A missing folder is a warning until setup runs. A roster setup
	// can't read is setup's to report.
	if dirs, err := missingAddDirs(t); err == nil {
		for _, d := range dirs {
			ui.Warn("add_dirs %s of %s is not there: %s prints the line that makes it", d.path, strings.Join(d.agents, ", "), names.Expand(names.Tool+" {setup}"))
		}
	}
	con.Log("%s", storeLine(machineOf(t.Machine)))
	said, warn := jobs.Catching(ctx, GitRead, machineOf(t.Machine).Jobs, f.ClonesIn(d)) // what each [jobs] rule catches: said, never a refusal
	printEach(con.Note, "jobs  ", said)
	printEach(con.Attn, "warning: ", append(warn, jobs.CoreWarnings(machineOf(t.Machine))...))
	return checkArmed(ctx, f.ClonesIn(d))
}

// storeLine is machine.toml's keeping rule read back: how long and how big
// each database may keep, "unlimited" where a limit is 0.
func storeLine(mc machine.Config) string {
	fleet, mach := mc.MaxBytes()
	ok, failed := mc.EdgeDays()
	return fmt.Sprintf("store  a fleet's database: detail %s, up to %s; the machine's: calls %s (failed %s), up to %s",
		daysText(mc.KeepDays()), sizeText(fleet), daysText(ok), daysText(failed), sizeText(mach))
}

// daysText is an age limit of n days, "unlimited" for retain.Forever.
func daysText(n int) string {
	if n == retain.Forever {
		return machine.Unlimited
	}
	return plural(n, "day", "days")
}

// sizeText is a size limit of n bytes in MiB, "unlimited" for 0.
func sizeText(n int64) string {
	if n <= 0 {
		return machine.Unlimited
	}
	return fmt.Sprintf("%d MiB", n>>20)
}

// readBy is who reads a place's run logs: [runs] for the project, and
// the teams that name it.
func readBy(p formation.RunLog) string {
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
