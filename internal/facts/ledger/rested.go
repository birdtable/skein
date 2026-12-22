package ledger

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// RestedLine is the line after head on machine's chain that says the Engine
// stopped by itself at at, nothing having needed it for grace.
func RestedLine(head spec.Head, machine, project string, at time.Time, grace time.Duration) ([]byte, error) {
	return Next(head, Line{Machine: machine, At: at.UTC(), Project: project, Action: Rested, By: byEngine,
		Reason: "the Engine stopped by itself: nothing had needed it for " + grace.String()})
}
