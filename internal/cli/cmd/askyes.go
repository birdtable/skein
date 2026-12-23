package cmd

// What a command that deletes does with its question: asked at a terminal,
// answered in advance by --yes, and a usage error where nobody can answer.

import (
	"strings"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// needsYes ends a command that asks first where nobody can answer: line is
// the one that answers in advance.
func needsYes(what, line string) int {
	return because(reasons.CauseNeedsYes, ending.As(ending.Usage, ui.Die("%s asks first, and nobody is here to answer: %s", what, line)))
}

// jsonActs refuses --json of a run that acts: it is the plan's form.
func jsonActs(instead string) int {
	return ending.As(ending.Usage, ui.Die("--json is the plan's form, so it is a dry run's: %s, or drop --json", instead))
}

// A Question is what a command that asks before it acts asks, as "remove
// builder", and what it is called where nobody can answer it, as "a removal".
type Question struct{ Ask, Noun string }

// A planned is a plan shown before its question: left is what a no leaves
// undone, in the plan's own words, "" where there is nothing to ask about.
type planned struct{ left string }

// asking is the plan under way of a command that asks (AskFirst), nil else.
var asking *planned //nolint:gochecknoglobals // one run's, as Typed is

// AskFirst runs a command that asks before it acts: run once as a dry run,
// which shows the plan, then the question, then run again to do it. --yes
// answers in advance, and run is made once. It asks nothing where the plan
// failed or changes nothing, and ends on a usage error where nobody can answer.
func AskFirst(q Question, yes bool, run func() int) int {
	con.SetDryRun(!yes)
	if yes {
		return run()
	}
	plan := &planned{}
	asking = plan
	code := run()
	asking = nil
	switch {
	case code != 0 || plan.left == "":
		return code
	case !CanAsk():
		return needsYes(q.Noun, yesLine("", ""))
	}
	ok, unasked := con.Confirm(q.Ask, "", "--yes")
	switch {
	case unasked != nil:
		return needsYes(q.Noun, yesLine("", ""))
	case !ok:
		return ui.End(ui.Done(plan.left))
	}
	con.SetDryRun(false)
	return run()
}

// yesLine is the line as it was typed, or fallback's where no line was, with
// more after it and --yes.
func yesLine(fallback, more string) string {
	line := typedLine(names.Expand(names.Tool + " " + fallback))
	if !strings.Contains(line+" ", " --yes ") {
		more += " --yes"
	}
	return line + more
}
