package statusread

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The state a stored row holds is the runtime's, with when it came to it by
// what told it, and is the same however much later it is read.
//
// What it costs when this fails: a quiet agent's row is written every round,
// or a screen says an agent waits since it was looked at.
func TestTheShownStateSaysSinceWhenAndDoesNotAge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 3, 9, 1, 0, 0, time.UTC)
	turnAt, askedAt, set := now.Add(-3*time.Minute), now.Add(-2*time.Minute), now.Add(-time.Hour)
	for _, c := range []struct {
		name, status string
		hook         *contract.HookReading
		state        contract.State
		since        time.Time
	}{
		{"idle by its hook", spec.StatusIdle, &contract.HookReading{Kind: contract.HookTurnEnd, At: turnAt, Turn: contract.HookTurnEnd, TurnAt: turnAt}, contract.Idle, turnAt},
		{"working by its hook", spec.StatusBusy, &contract.HookReading{Kind: contract.HookTurnStart, At: turnAt, Turn: contract.HookTurnStart, TurnAt: turnAt}, contract.Working, turnAt},
		{"waiting by its hook", spec.StatusBusy, &contract.HookReading{Kind: contract.HookAttention, Detail: "permission", Call: "Bash", At: askedAt, Turn: contract.HookTurnStart, TurnAt: turnAt}, contract.WaitingOnYou, askedAt},
		{"idle by its record", spec.StatusIdle, nil, contract.Idle, set},
		{"working by its record", spec.StatusBusy, nil, contract.Working, set},
	} {
		read := func(at time.Time) spec.ShownState {
			a := observed.Agent{Alive: spec.Yes, Records: []spec.SessionRead{{Source: spec.SourceList,
				Record: spec.Session{SessionID: "s-a1", PID: 7, Status: c.status, StatusUpdatedAt: set.UnixMilli()}}}}
			if c.hook != nil {
				hook := *c.hook
				hook.Session, hook.Asked = "s-a1", at
				a.Hook = &hook
			}
			p := observed.Project{Found: map[string][]spec.SessionRead{"a1": a.Records}}
			d := observe.Derive(a, p, func(int, string) spec.Tri { return spec.Yes }, observed.Drift{}).Derived
			return shownState(d, a)
		}
		first := read(now)
		if first.State != string(c.state) || !first.Since.Equal(c.since) {
			t.Errorf("%s: shown %q since %s, want %q since %s", c.name, first.State, first.Since, c.state, c.since)
		}
		if later := read(now.Add(30 * time.Second)); later != first {
			t.Errorf("%s: 30 s later it is shown as %+v, was %+v", c.name, later, first)
		}
		if strings.Contains(first.Note, "it asks for") {
			t.Errorf("%s: the note %q repeats what it asks for", c.name, first.Note)
		}
	}
}

// A report gives each agent's shown state beside its state.
//
// What it costs when this fails: every row loses since when, and what a
// waiting agent waits on.
func TestAReportGivesTheShownState(t *testing.T) {
	t.Parallel()
	alive := func(int, string) spec.Tri { return spec.Yes }
	got := Reader{Dirs: paths.Dirs{State: isolate.TempDir(t)}, Project: "tidy", Alive: alive, Holder: alive, Now: time.Now}.
		Report(t.Context(), Input{Ledger: &ledger.Taken{}, Members: []Member{{Name: "a1"}}})
	if len(got.Agents) != 1 || got.Agents[0].State == "" || got.Agents[0].Shown.State != got.Agents[0].State {
		t.Errorf("read %+v, want one agent shown in the state it is in", got.Agents)
	}
}
