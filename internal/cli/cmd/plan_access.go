package cmd

// An access finding in the plan (#2489, G-603): the line doctor prints for a
// missing login is printed once, at the plan's top, in its own words, and
// each start it holds back points to it by its id. A hundred agents held
// back by one login are one finding and a hundred short lines, never the
// finding a hundred times.

import "github.com/birdtable/skein/internal/plan"

// printFindings prints the line of each access finding that blocks a start
// of p, once.
func printFindings(p plan.Plan, told func(string) bool) {
	for _, a := range p.Findings() {
		if told("finding " + a.Reason) {
			con.Info("%s%s", con.Column(con.Bad("finding"), 13), a.Reason)
		}
	}
}

// printBlocked is a blocked start's line: "see" its access finding's id, or
// its reason, folded with every other start blocked for that reason.
func printBlocked(a plan.Action, folds map[string]*fold, told func(string) bool) {
	if a.Finding != "" {
		if told(a.Do + " " + a.Agent + " see " + a.Finding) {
			con.Info("%s%s%s", con.Column(con.Bad(a.Do), 13), con.Column(a.Agent, 20), "see "+a.Finding)
		}
		return
	}
	if who, ok := folds[a.Reason].line(a.Agent); ok && told(a.Do+" "+who+" "+a.Reason) {
		con.Info("%s%s%s%s", con.Column(con.Bad(a.Do), 13), con.Column(who, 20), a.Reason, folds[a.Reason].count())
	}
}
