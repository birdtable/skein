package cmd

// What doctor says of the guards an agent's runtime cannot hold (#2325;
// roster.CannotHold, #2323): app/doctor words each finding with its fix, and
// this reads the roster's agents and the runtime's declaration and prints
// them as warnings. Nothing is refused here, so doctor exits as it did.

import (
	"fmt"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/doctor/holds"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// guardFindings is a line for each guard each of the roster's agents runs
// without, none with no roster. A runtime that declares nothing is said to
// be unread: a guard is never held for want of a declaration (R9).
func guardFindings(d paths.Dirs, file string) []string {
	t := loadedRoster(d, file)
	if t == nil {
		return nil
	}
	caps := spec.Wired.Runtime("").Doctor.Declared()
	if len(caps) == 0 {
		return []string{"the guards: not read, the runtime declares none, so which of them an agent holds is unknown"}
	}
	return guardLines(t.Agents(), caps, holds.Rule)
}

// guardLines is a line for each guard each of agents' runtime, declaring caps,
// cannot hold by rule: the guard, why, the fix and that nothing is refused.
func guardLines(agents []string, caps spec.Caps, rule doctor.CannotHold) []string {
	var in []doctor.Agent
	for _, name := range agents {
		in = append(in, doctor.Agent{Name: name, Caps: caps})
	}
	var out []string
	for _, f := range doctor.Guards(in, rule) {
		out = append(out, fmt.Sprintf("%s: the runtime cannot hold %s (%s); %s; %s", f.Agent, f.Guard, f.Reason, f.Fix, f.Refuse))
	}
	return out
}
