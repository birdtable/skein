package cmd

import (
	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/plan"
)

// renamedDenies is a warning for each deny rule on a name 0.6 retires: what a
// start denies beside it, and the file and line to change.
func (fl *crew) renamedDenies() []string {
	var out []string
	for _, w := range fl.Tree.RenamedDenies() {
		out = append(out, w.String())
	}
	return out
}

// printNotes prints on to p's notes, each when told says it is new, and returns now.
func printNotes(to *ui.Session, p plan.Plan, told func(string) bool, now map[string]bool) map[string]bool {
	for _, n := range p.Notes {
		if told("note: " + n) {
			to.Info("%s", to.Note("note: "+n))
		}
	}
	return now
}
