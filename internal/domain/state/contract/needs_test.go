package contract

import "testing"

// One rule says what needs a person: a question or dialog, a
// stall, a start only a person can unblock, and the Engine down; never an
// agent queued behind its lead or an account, nor one paused or off.
//
// What it costs when this fails: the app, fleet show and the agent tree
// count needs differently, and a person chases an agent that waits on
// nobody, or misses the one that waits on them.
func TestNeedForCountsOnlyWhatAPersonUnblocks(t *testing.T) {
	t.Parallel()
	needs := []struct {
		a    Seen
		want Need
	}{
		{Seen{State: WaitingOnYou, WaitingFor: "permission prompt"}, NeedPermission},
		{Seen{State: WaitingOnYou, WaitingFor: "trust this folder: /w"}, NeedLogin},
		{Seen{State: WaitingOnYou}, NeedQuestion},
		{Seen{State: Working, Stalled: true}, NeedStalled},
		{Seen{State: Queued, HeldBy: "disk"}, NeedGuard},
		{Seen{State: Queued, HeldBy: "setup"}, NeedGuard},
	}
	for _, c := range needs {
		if got, ok := NeedFor(c.a); !ok || got != c.want {
			t.Errorf("%+v: %q %v, want %q", c.a, got, ok, c.want)
		}
	}
	for _, a := range []Seen{
		{State: Queued, HeldBy: "cap"}, // these start as room frees
		{State: Queued, HeldBy: "share"},
		{State: Queued, HeldBy: "kind"},
		{State: Queued, HeldBy: "machine"},
		{State: Queued, HeldBy: "memory"},
		{State: Queued, HeldBy: "queue"},   // behind its lead or another start
		{State: Queued, HeldBy: "account"}, // resets by itself
		{State: Queued, HeldBy: "phase"},   // paused
		{State: Queued, HeldBy: "holder"},
		{State: Queued},
		{State: Held, HeldBy: "disk"},
		{State: Exited}, {State: Done}, {State: NotStarted},
		{State: StoppedUnexpectedly}, {State: Unknown}, {State: Idle}, {State: Working},
	} {
		if got, ok := NeedFor(a); ok {
			t.Errorf("%+v is a need: %q", a, got)
		}
	}
}

// People see four states and --json the eleven: every one of the eleven
// falls in exactly one of the four, and Unknown in none.
func TestEveryStateIsOneOfFour(t *testing.T) {
	t.Parallel()
	for _, s := range All() {
		if _, ok := GroupOf(s); !ok {
			t.Errorf("%s is none of the four", s)
		}
	}
	if g, ok := GroupOf(Unknown); ok {
		t.Errorf("unknown is %s, want none", g)
	}
	for s, want := range map[State]Group{WaitingOnYou: GroupRunning, StandingDown: GroupRunning, Queued: GroupQueued, Held: GroupOff, StoppedUnexpectedly: GroupDown} {
		if g, _ := GroupOf(s); g != want {
			t.Errorf("%s is %s, want %s", s, g, want)
		}
	}
}

// The count line counts each agent once, needs-you inside running, and the
// Engine down as one more need.
func TestTallyIsTheCountLine(t *testing.T) {
	t.Parallel()
	agents := []Seen{
		{State: Working}, {State: WaitingOnYou}, {State: Idle, Stalled: true},
		{State: Queued, HeldBy: "cap"}, {State: Queued, HeldBy: "disk"},
		{State: Held}, {State: Exited},
		{State: StoppedUnexpectedly},
		{State: Unknown},
	}
	got := Tally(agents, true)
	want := Count{Running: 3, Queued: 2, Off: 2, Down: 1, Unread: 1, NeedsYou: 4}
	if got != want {
		t.Errorf("Tally = %+v, want %+v", got, want)
	}
	if n := Tally(agents, false).NeedsYou; n != 3 {
		t.Errorf("with the Engine up, %d need you, want 3", n)
	}
}

// A count line says every group that has an agent and leaves out the rest.
//
// What it costs when this fails: a queued or crashed agent shows nowhere.
func TestCountLine(t *testing.T) {
	t.Parallel()
	for want, c := range map[string]Count{
		"6 running (2 need you) · 10 queued · 11 off · 1 down": {Running: 6, NeedsYou: 2, Queued: 10, Off: 11, Down: 1},
		"nothing running":                    {},
		"nothing running · 2 off":            {Off: 2},
		"0 running (1 needs you) · 1 queued": {NeedsYou: 1, Queued: 1},
		"0 running · 3 unread":               {Unread: 3},
	} {
		if got := c.Line(); got != want {
			t.Errorf("%+v says %q, not %q", c, got, want)
		}
	}
}
