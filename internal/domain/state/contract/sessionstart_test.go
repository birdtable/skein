package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A session start reads idle, or starting before a first turn, until a tool
// event comes after it: from then a turn is on.
//
// What it costs when this fails: a session whose turn's start was not read
// shows idle while its tools run, and may be parked at work.
func TestAToolEventAfterASessionStartReadsWorking(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		after bool
		turn  spec.Tri
		want  State
	}{
		"no tool yet":             {false, spec.Yes, Idle},
		"no tool, no turn yet":    {false, spec.No, Starting},
		"a tool":                  {true, spec.Yes, Working},
		"a tool, no turn counted": {true, spec.No, Working},
	} {
		d, ok := HookSays(&HookReading{Session: "s1", Kind: HookSessionStart, ToolAfter: c.after}, c.turn)
		if !ok || d.State != c.want {
			t.Errorf("%s: %+v, %t, want %s", name, d, ok, c.want)
		}
	}
}
