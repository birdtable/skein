package cmd

import (
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// runtimeNotes are the notes of the runtime an agent runs in, when it says
// any (spec.Noter): what it is not known to do whole, once for the roster.
func (fl *crew) runtimeNotes() []string {
	if len(fl.agents) == 0 {
		return nil
	}
	rt := fl.deps(nil).Runtime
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

// printNotes prints p's notes, each when told says it is new, and returns now.
func printNotes(p plan.Plan, told func(string) bool, now map[string]bool) map[string]bool {
	for _, n := range p.Notes {
		if told("note: " + n) {
			con.Info("%s", con.Note("note: "+n))
		}
	}
	return now
}
