package cmd

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// Skein's failures and refusals come newest first, each apart, and an agent
// whose session ended is named once; a session cleared or resumed is no exit.
//
// What it costs when this fails: the app tells a person an agent left that
// is still at its prompt, or hides a start that failed.
func TestTheAppTellsFailuresRefusalsAndExitsApart(t *testing.T) {
	t.Parallel()
	var s tui.Since
	end := func(agent, reason string) spec.SpoolEvent {
		return spec.SpoolEvent{Agent: agent, Kind: spec.SpoolSessionEnd, Data: map[string]any{"reason": reason}}
	}
	happened(&s, []ledger.Line{
		{Agent: "hub", Action: ledger.FailedAction, Reason: "first"}, {Agent: "tester", Action: ledger.Refused, Reason: "no room"},
		{Agent: "hub", Action: ledger.FailedAction, Reason: "second"}, {Agent: "scribe", Action: ledger.RefusedStop, Reason: "unsaved work"},
	}, []spec.SpoolEvent{end("scribe", "clear"), end("tester", "other"), end("hub", "resume"), end("tester", "logout"), end("", "other")})
	reasons := func(hs []tui.Happened) (out []string) {
		for _, h := range hs {
			out = append(out, h.Reason)
		}
		return out
	}
	if got := reasons(s.Failed); !slices.Equal(got, []string{"second", "first"}) {
		t.Errorf("the failures are %q", got)
	}
	if got := reasons(s.Refused); !slices.Equal(got, []string{"unsaved work", "no room"}) {
		t.Errorf("the refusals are %q", got)
	}
	if !slices.Equal(s.Exited, []string{"tester"}) {
		t.Errorf("the exits are %q", s.Exited)
	}
}

// A failure is a start's where apply says it was starting the agent, and any
// other action's is not.
//
// What it costs when this fails: a note that didn't reach a lead is counted as a
// start that failed.
func TestOnlyAStartsFailureIsCountedAsAStart(t *testing.T) {
	t.Parallel()
	for reason, want := range map[string]bool{
		"start: no room": true, "resume: its session is held": true, "restart: the pane did not close": true,
		"worktree: the folder is there": false, "telling hub it start: no answer": false, "": false,
	} {
		if got := startFailed(reason); got != want {
			t.Errorf("%q is a start's failure: %v, want %v", reason, got, want)
		}
	}
}
