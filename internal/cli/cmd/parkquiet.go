package cmd

// A park under another command's plan, which says the park itself: the
// park's own plan line, its closing line and the worker's lines are left
// out, and a refusal is said as ever.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ParkOptions are park's argument. Quiet is a park under another command's
// plan, which says the park itself.
type ParkOptions struct {
	File, Name string
	// Names are the agents to pause where more than one is named, and Team
	// has every running agent of one team paused, in place of Name.
	Names []string
	Team  string
	Quiet bool
	Wait  time.Duration
	For   string // plan.EngineStop for a park a stop of the Engine makes first
}

// says is the park's plan line, left out where o is quiet.
func (o ParkOptions) says(format string, args ...any) {
	if !o.Quiet {
		con.Change(format, args...)
	}
}

// ends is the park's closing line and its code, left unsaid where o is
// quiet.
func (o ParkOptions) ends(ctx context.Context, e ui.Ending) int {
	if o.Quiet {
		return 0
	}
	return closed(ctx, e)
}
