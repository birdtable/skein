package ledger

// The line for a compaction of a database's file after its sweep.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CompactedReason is a Compacted line's reason: the file's bytes before and
// after and the writer's statements run again on the copy; or why it did
// not run (its free blocks, its disk); or what failed, the file then left
// as it was.
func CompactedReason(c spec.Compacted, err error) string {
	switch {
	case err != nil:
		return fmt.Sprintf("not compacted, the file left as it was: %v", err)
	case c.Skipped != "":
		return "not compacted: " + c.Skipped
	}
	return fmt.Sprintf("%d bytes to %d, %d of %d blocks were free; %d statements run again on the copy; took %s",
		c.Before, c.After, c.Free, c.Blocks, c.Replayed, c.Took.Round(time.Millisecond))
}

// byEngine is who writes the Engine's own lines.
const byEngine = "engine"

// engineLine is machine's line, with no place on its chain yet, for what the
// Engine did to project's database at at.
func engineLine(machine, project string, at time.Time, action, reason string) ([]byte, error) {
	return programLine(machine, project, byEngine, at, action, reason)
}

// CompactedLine is machine's line, with no place on its chain yet, that says
// what a compaction of project's database by the program by, the Engine for
// "", did at at, or why it did not.
func CompactedLine(machine, project, by string, at time.Time, c spec.Compacted, err error) ([]byte, error) {
	return programLine(machine, project, by, at, Compacted, CompactedReason(c, err))
}

// programLine is engineLine for what the program by did, the Engine for "".
func programLine(machine, project, by string, at time.Time, action, reason string) ([]byte, error) {
	return json.Marshal(Line{Machine: machine, At: at.UTC(), Project: project, Action: action, By: cmp.Or(by, byEngine), Reason: reason})
}
