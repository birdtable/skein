package ledger

import (
	"encoding/json"
	"time"
)

// RestedLine is machine's line, with no place on its chain yet, that says the
// Engine stopped by itself at at, nothing having needed it for grace.
func RestedLine(machine, project string, at time.Time, grace time.Duration) ([]byte, error) {
	return json.Marshal(Line{Machine: machine, At: at.UTC(), Project: project, Action: Rested, By: byEngine,
		Reason: "the Engine stopped by itself: nothing had needed it for " + grace.String()})
}
