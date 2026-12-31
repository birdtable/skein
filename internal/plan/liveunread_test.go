package plan

import (
	"strings"
	"testing"
	"time"
)

// A down on-demand agent whose folder was not read is left down and said to
// be unread, with its pane there or not, and still counts as waiting on a
// note.
//
// What it costs when this fails: a plan reads as if the agent held no work,
// and nobody looks (R5).
func TestADownAgentsUnreadFolderIsNamed(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	const why = "not read since its last run"
	for _, dead := range []bool{false, true} {
		w := World{Sweep: Sweep{Restart: true}, Agents: []Agent{{Name: "builder-2", OnDemand: true}},
			Observed: map[string]Observed{"builder-2": {RanAt: now.Add(-time.Hour), LiveUnread: why, Dead: dead}}}
		a := Make(t.Context(), w, guards(9), now).Actions[0]
		if a.Starts() || !strings.HasSuffix(a.Reason, "its folder is unread, so work it may hold starts nothing: "+why) {
			t.Errorf("dead %t: %s %q, want no start and its folder named unread", dead, a.Do, a.Reason)
		}
		if !dead && !a.OnANote() {
			t.Errorf("%q does not count as left to a note", a.Reason)
		}
	}
}
