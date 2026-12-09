package cmd

import (
	"strings"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// budgetsRefused is whether check refuses the roster for finds, each finding
// in its [budgets] and its kinds' budgets, a mode among them: a budget warns
// and never stops. It says each, and sets code.
func budgetsRefused(finds []string, code *int) bool {
	if len(finds) == 0 {
		return false
	}
	*code = ending.As(ending.NotReady, ui.Die("%s", strings.Join(finds, "\n")))
	return true
}
