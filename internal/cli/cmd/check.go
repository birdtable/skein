package cmd

// check, whether skein.toml holds and is one clean tree, and every file
// beside it: the machine's, each kind's and each agent's, with what has
// grown crowded, and what each [jobs] rule catches.

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// CheckOptions are check's flags.
type CheckOptions struct {
	File string
	// Suggest prints the single-file roster split into kinds/ and agents/,
	// and writes nothing (R1).
	Suggest bool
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
	said, warn := jobs.Catching(ctx, GitRead, t.Machine.Jobs, f.ClonesIn(d)) // what each [jobs] rule catches: said, never a refusal (G-537)
	printEach(con.Note, "jobs  ", said)
	printEach(con.Attn, "warning: ", warn)
	if code = checkArmed(ctx, f.ClonesIn(d)); !o.Suggest {
		return code
	}
	sp, ok := t.Suggest()
	if !ok {
		con.Log("nothing to split: no [[agent]] or [[kind]] block holds settings")
		return 0
	}
	_, _ = io.WriteString(configOut(), SplitText(sp))
	return 0
}

// SplitText is check --suggest's text: each file to write, then the cards
// to move, then what to run.
func SplitText(sp config.Split) string {
	var b strings.Builder
	b.WriteString("The split, with every agent's config as it is now. Nothing is written.\n")
	for _, f := range sp.Files {
		fmt.Fprintf(&b, "\n# %s\n%s", f.Path, f.Content)
	}
	if len(sp.Moves) > 0 {
		b.WriteString("\n# the cards, each its kind's or its agent's Markdown now\n")
		count := map[string]int{}
		for _, m := range sp.Moves {
			count[m.From]++
		}
		for _, m := range sp.Moves {
			verb := "git mv"
			if count[m.From] > 1 {
				verb = "cp"
			}
			fmt.Fprintf(&b, "%s %s %s\n", verb, m.From, m.To)
		}
	}
	fmt.Fprintf(&b, "\nThen: %s\n", names.Expand(names.Tool+" {check}, and "+names.Tool+" {config} show <agent> for any agent"))
	return b.String()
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
