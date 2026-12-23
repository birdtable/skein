package hooks

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
)

// The brief's fetch, at its longest, leaves the SessionStart hook ten
// seconds for the rest of its work.
//
// What it costs when this fails: on a loaded machine the runtime ends the
// hook before it answers, and the session runs with no brief and watches no
// file, so no note reaches it until its turn ends.
func TestTheBriefsFetchLeavesItsHookTimeToAnswer(t *testing.T) {
	t.Parallel()
	if left := hookask.TimeoutBrief*time.Second - briefFetch; left < 10*time.Second {
		t.Errorf("the brief's fetch may leave its hook %s, want 10s or more", left)
	}
}
