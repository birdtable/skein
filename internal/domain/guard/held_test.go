package guard

import (
	"errors"
	"testing"
)

// A message to a roster agent whose session does not run is denied and
// held; one that runs, one to no roster agent and one to the sender itself
// go to Claude; and a message to a running agent the operator is focused
// on waits for the focus.
//
// What it costs when this fails: a lead's ticket to an asleep builder goes
// nowhere, or a message to a running teammate is held for nothing.
func TestHeldDecidesOnWhetherTheReceiverRuns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		in   HeldInput
		deny bool
		why  string
	}{
		{"running", HeldInput{Sender: "hub", Receiver: "builder-2", Runs: true}, false, ""},
		{"down", HeldInput{Sender: "hub", Receiver: "builder-2"}, true, HeldDown},
		{"no roster agent", HeldInput{Sender: "hub"}, false, ""},
		{"the sender itself", HeldInput{Sender: "hub", Receiver: "hub"}, false, ""},
		{"running and focused", HeldInput{Sender: "hub", Receiver: "builder-2", Runs: true, Focused: true}, true, HeldFocused},
		{"down and focused", HeldInput{Sender: "hub", Receiver: "builder-2", Focused: true}, true, HeldDown},
	} {
		d := Held(c.in)
		if d.Deny != c.deny || d.Held || d.Reason != c.why {
			t.Errorf("%s: %+v, want deny=%v %q", c.name, d, c.deny, c.why)
		}
	}
}

// A state that could not be read lets the message go and says what was
// unread; it is never read as down (R9, R5).
//
// What it costs when this fails: a running teammate's message is held and
// never reaches it because ps hiccuped.
func TestHeldFailsOpenOnAnUnreadState(t *testing.T) {
	t.Parallel()
	bad := errors.New("ps: operation not permitted")
	for name, in := range map[string]HeldInput{
		"runs unread": {Sender: "hub", Receiver: "builder-2", RunsErr: bad},
		"read failed": {Sender: "hub", Receiver: "builder-2", ReadErr: bad},
	} {
		d := Held(in)
		if d.Deny || !d.Held || d.Reason == "" {
			t.Errorf("%s: %+v, want a let-through that says why", name, d)
		}
	}
}
