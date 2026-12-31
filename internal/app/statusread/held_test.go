package statusread_test

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
)

// What it costs when this fails: a start the Host holds reads as an agent
// that stopped, or a running one reads as queued.
func TestAHeldStartReadsAsQueued(t *testing.T) {
	t.Parallel()
	q := &heldfake.Queue{}
	for _, agent := range []string{"builder-2", "hub"} {
		if err := q.HoldStart(t.Context(), spec.HostQueued{Project: "acme", Machine: agentrows.Machine(), Agent: agent,
			WaitsFor: spec.WaitsForPlace, Reason: "machine cap 1 reached"}); err != nil {
			t.Fatal(err)
		}
	}
	open := func(string) spec.EngineHostQueue { return q }
	held := statusread.ReadHeld(t.Context(), true, open, "", "acme")
	for agent, want := range map[string]contract.State{"builder-2": contract.Queued, "hub": contract.Working, "e2e": contract.Exited} {
		state, why, note := string(contract.Exited), "", "ended"
		if agent == "hub" {
			state = string(contract.Working)
		}
		held.Mark(agent, false, &state, &why, &note)
		if state != string(want) || (want == contract.Queued) != (why == "queued: machine cap 1 reached" && note == "") {
			t.Errorf("%s reads %q %q %q, want %q", agent, state, why, note, want)
		}
	}
	for gone, want := range map[bool]contract.State{true: contract.Queued, false: contract.Unknown} {
		state, why, note := string(contract.Unknown), "its last session has ended", ""
		if held.Mark("builder-2", gone, &state, &why, &note); state != string(want) {
			t.Errorf("an unknown one, gone %v, reads %s, want %s", gone, state, want)
		}
	}
	if got := statusread.ReadHeld(t.Context(), false, open, "", "acme"); got.Reasons != nil || got.Unread != "" {
		t.Errorf("a fleet not asked reads %+v", got)
	}
	q.Down = errors.New("no socket")
	if got := statusread.ReadHeld(t.Context(), true, open, "", "acme"); got.Unread == "" {
		t.Error("an Engine that does not answer is said nowhere")
	}
}
