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

// jsonActs refuses --json beside the flag that acts: it is the plan's form.
func jsonActs(flag string) int {
	return ending.As(ending.Usage, ui.Die("--json is the plan's form, so it is a dry run's: drop %s, or --json", flag))
}

// yesLine is the line as it was typed, without --apply, or fallback's where
// no line was, with more after it and --yes.
func yesLine(fallback, more string) string {
	line := strings.TrimSuffix(Typed, " --apply")
	if line == "" {
		line = names.Expand(names.Tool + " " + fallback)
	}
	if !strings.Contains(line+" ", " --yes ") {
		more += " --yes"
	}
	return line + more
}
