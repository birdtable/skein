package superset

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// The writes a caller reaches past the launcher's edge are refused for a
// step that was left; the edge refuses the rest (app/edges).
//
// What it costs when this fails: a round its fleet gave up on still changes
// a session or a workspace the next round has read.
func TestAWritePastTheEdgeIsRefusedForAStepThatWasLeft(t *testing.T) {
	t.Parallel()
	leftstep.Refused(t, &Launcher{}, "Retire", "Move", "ArchiveOrphan", "PressEnter")
}
