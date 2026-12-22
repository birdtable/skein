package claude

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// What a start writes in Claude's own files is refused for a step that was
// left.
//
// What it costs when this fails: a round its fleet gave up on rewrites a
// config home while the next round's start writes it, and one of the two
// folders is left at the trust dialog.
func TestClaudesFilesAreNotWrittenForAStepThatWasLeft(t *testing.T) {
	t.Parallel()
	leftstep.Refused(t, &Claude{}, "Trust", "TrustAdded", "Accept", "ApproveMoves")
}
