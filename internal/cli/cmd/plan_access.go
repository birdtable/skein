package cmd

// An access finding in the plan: the line doctor prints for a
// missing login is printed once, at the plan's top, in its own words, and
// each start it holds back points to it by its id. A hundred agents held
// back by one login are one finding and a hundred short lines, never the
// finding a hundred times.

import (
	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/plan"
)

// printFindings prints the line of each access finding that blocks a start
// of p, once.
func printFindings(to *ui.Session, p plan.Plan, told func(string) bool) {
	for _, a := range p.Findings() {
		if told("finding " + a.Reason) {
			to.Info("%s%s", to.Column(to.Bad("finding"), 13), a.Reason)
		}
	}
}

// printBlocked is a blocked start's line: "see" its access finding's id, or
// its reason, folded with every other start blocked for that reason.
func printBlocked(to *ui.Session, a plan.Action, folds map[string]*fold, told func(string) bool) {
	if a.Finding != "" {
		if told(a.Do + " " + a.Agent + " see " + a.Finding) {
			to.Info("%s%s%s", to.Column(to.Bad(a.Do), 13), to.Column(a.Agent, 20), "see "+a.Finding)
		}
		return
	}
	if who, ok := folds[a.Reason].line(a.Agent); ok && told(a.Do+" "+who+" "+a.Reason) {
		to.Info("%s%s%s%s", to.Column(to.Bad(a.Do), 13), to.Column(who, 20), a.Reason, folds[a.Reason].count())
	}
}
