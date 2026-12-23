package state

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
)

// Needs you is what a person can act on now: a waiting permission prompt
// or question is, and an account at its limit (the agent queued or
// running), a queued start, a crash and an unknown state are not.
//
// What it costs when this fails: the list fills with things nobody can
// do anything about, and the one prompt that holds an agent is missed.
func TestOnlyWhatAPersonCanDoNowIsANeed(t *testing.T) {
	for _, c := range []struct {
		s    contract.State
		note string
		want Need
	}{
		{contract.WaitingOnYou, "permission prompt", NeedPermission},
		{contract.WaitingOnYou, "sandbox request", NeedPermission},
		{contract.WaitingOnYou, "input needed", NeedQuestion},
		{contract.WaitingOnYou, "", NeedQuestion},
		{contract.WaitingOnYou, "trust this folder", NeedLogin},
	} {
		if got, ok := NeedFor(contract.Seen{State: c.s, WaitingFor: c.note}); !ok || got != c.want {
			t.Errorf("%s (%q): %q %v, want %q", c.s, c.note, got, ok, c.want)
		}
	}
	for _, s := range []contract.State{contract.Queued, contract.Unknown, contract.StoppedUnexpectedly, contract.Working, contract.Idle, contract.Held, contract.StandingDown, contract.NotStarted, contract.Exited} {
		if got, ok := NeedFor(contract.Seen{State: s, WaitingFor: "at its 5-hour limit", HeldBy: "account"}); ok {
			t.Errorf("%s is a need: %q", s, got)
		}
	}
}
