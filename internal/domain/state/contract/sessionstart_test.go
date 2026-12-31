package contract

import "testing"

// A session start reads idle, a first turn had or not, until a tool event
// comes after it: from then a turn is on.
//
// What it costs when this fails: a session whose turn's start was not read
// shows idle while its tools run, and may be parked at work.
func TestAToolEventAfterASessionStartReadsWorking(t *testing.T) {
	t.Parallel()
	for after, want := range map[bool]State{false: Idle, true: Working} {
		d, ok := HookSays(&HookReading{Session: "s1", Kind: HookSessionStart, ToolAfter: after})
		if !ok || d.State != want {
			t.Errorf("a tool event after it %t: %+v, %t, want %s", after, d, ok, want)
		}
	}
}
