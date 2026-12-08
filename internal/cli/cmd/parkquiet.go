package cmd

// A park under another command's plan, which says the park itself: the
// park's own plan line, its closing line and the worker's lines are left
// out, and a refusal is said as ever.

import (
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ParkOptions are park's argument. Quiet is a park under another command's
// plan, which says the park itself.
type ParkOptions struct {
	File, Name string
	Quiet      bool
}

// says is the park's plan line, left out where o is quiet.
func (o ParkOptions) says(format string, args ...any) {
	if !o.Quiet {
		con.Change(format, args...)
	}
}

// ends is the park's closing line and its code, left unsaid where o is
// quiet.
func (o ParkOptions) ends(e ui.Ending) int {
	if o.Quiet {
		return 0
	}
	return closed(e)
}

// quietApplied is applied's end, unsaid where quiet and the worker parked
// it: a refusal is said as ever.
func quietApplied(quiet bool, done spec.EngineApplied) int {
	if quiet && done.Code == 0 {
		return 0
	}
	return applied(done)
}
