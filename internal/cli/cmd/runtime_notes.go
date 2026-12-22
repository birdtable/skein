package cmd

import (
	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// runtimeNotes are the notes of the runtime an agent runs in, when it says
// any (spec.Noter): what it is not known to do whole, once for the roster.
func (fl *crew) runtimeNotes() []string {
	if len(fl.Agents) == 0 {
		return nil
	}
	rt := fl.runtime()
	n, ok := rt.(spec.Noter)
	if !ok {
		return nil
	}
	var out []string
	for _, line := range n.Notes() {
		out = append(out, rt.Name()+": "+line)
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
