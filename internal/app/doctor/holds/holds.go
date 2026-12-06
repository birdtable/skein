// Package holds is doctor's reading of the guards an agent's runtime cannot
// hold (#2325): the roster's rule, CannotHold, in the shape app/doctor
// takes. It sits between doctor and the roster's rule, which doctor's own
// package does not import, so neither imports the other, and the surface
// calls no roster.
package holds

import (
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Rule is roster.CannotHold as doctor.Guards takes it: each guard the
// capabilities caps, for an agent that uses uses, cannot hold, and why.
func Rule(caps spec.Caps, uses []spec.Capability) []doctor.Unheld {
	var out []doctor.Unheld
	for _, u := range roster.CannotHold(caps, uses) {
		out = append(out, doctor.Unheld{Guard: u.Guard, Reason: u.Reason})
	}
	return out
}
