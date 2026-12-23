package plan

import "testing"

// A park a round made names the agent it made room for, from either of the
// round's reasons; a park for anything else names none.
//
// What it costs when this fails: a paused agent never says why, or names the
// wrong agent for it.
func TestARoundsParkSaysWhomItMadeRoomFor(t *testing.T) {
	t.Parallel()
	for held, want := range map[string]string{
		"made room: idle 12m0s at its prompt, past its park_after of 10m0s, and builder waits on the cap": "builder",
		"made room: idle 12m0s at its prompt, the longest, and web-lead waits on memory":                  "web-lead",
		"made room: something else": "",
		EngineStop:                  "",
		RelinkHold:                  "",
		"":                          "",
	} {
		if got := RoomFor(Stop{Reason: Parked, For: held}); got != want {
			t.Errorf("%q made room for %q, not %q", held, got, want)
		}
	}
}
