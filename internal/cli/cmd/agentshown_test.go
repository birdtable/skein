package cmd

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// keptShown records what a worker sends of what is shown of its agents.
type keptShown struct {
	mu   sync.Mutex
	sent [][]spec.AgentShown
}

func (k *keptShown) ShowAgents(_ context.Context, _ string, shown []spec.AgentShown) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sent = append(k.sent, slices.Clone(shown))
	return nil
}

func (*keptShown) AgentsShown(context.Context, string) ([]spec.AgentShown, error) { return nil, nil }

// taken is the messages sent since it was last asked.
func (k *keptShown) taken() [][]spec.AgentShown {
	k.mu.Lock()
	defer k.mu.Unlock()
	was := k.sent
	k.sent = nil
	return was
}

// A worker's first round sends every agent's row in one message. A turn's
// start sends its agent's alone, with no round, and the round an agent's
// event wakes sends that agent's alone.
//
// What it costs when this fails: one agent's event writes the whole fleet's
// rows, or a screen calls an agent idle after it was given work.
func TestARoundSendsTheRowsOfTheAgentsThatMoved(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := tenRunning(t)
	kept := &keptShown{}
	swap(t, &EngineShown, func(string) spec.ShownAgents { return kept })
	why, _, _ := eventRound(t, p, func(moves chan<- spec.Moved) {
		first := kept.taken()
		if len(first) != 1 || len(first[0]) != 10 {
			t.Errorf("the first round sent %d messages, want one of ten agents: %+v", len(first), first)
			return
		}
		for _, a := range first[0] {
			if a.State == nil || a.State.State != string(contract.Idle) || a.Context == nil || a.Context.Used != nil || a.Context.Why == "" || a.Need == nil || a.Need.Need != "" {
				t.Errorf("%s is sent as %+v, want it idle, its context unread with a why, and needing nothing", a.Agent, a)
			}
		}
		moves <- turn("a3", spec.SpoolTurnStart)
		var begun [][]spec.AgentShown
		for end := time.Now().Add(20 * time.Second); len(begun) == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) { //nolint:forbidigo // sleep-polls: a real worker's send, which signals nothing
			begun = kept.taken()
		}
		if len(begun) != 1 || len(begun[0]) != 1 || begun[0][0].Agent != "a3" || begun[0][0].State.State != string(contract.Working) {
			t.Errorf("a3's turn start sent %+v, want a3 alone, working", begun)
		}
		p.sessions(t, func(list []map[string]any) []map[string]any {
			for _, s := range list {
				if s["name"] == "a9" {
					s["status"] = "busy"
				}
			}
			return list
		})
		moves <- turn("a9", spec.SpoolTurnEnd)
	})
	if why != "changed: the session of a9, turn.end" {
		t.Errorf("the next round ran for %q", why)
	}
	last := kept.taken()
	if len(last) != 1 || len(last[0]) != 1 || last[0][0].Agent != "a9" || last[0][0].State.State != string(contract.Working) {
		t.Errorf("the round of a9 sent %+v, want a9 alone, working", last)
	}
}

// What the launcher says of a pane is in the row, without the words the
// report's note adds; and a state decided after its session was read takes
// nothing of the reading it replaced.
//
// What it costs when this fails: a screen shows an agent whose list could
// not be read as idle since an hour ago.
func TestTheRowHasTheStateTheReportEndsWith(t *testing.T) {
	t.Parallel()
	a := AgentStatus{Name: "a1", State: string(contract.StoppedUnexpectedly), Note: "with you", started: time.Now(), shown: spec.ShownState{State: string(contract.StoppedUnexpectedly)}}
	markPane(&a, spec.Holding{}, errors.New("no answer"))
	if s := a.shownState(); s.State != a.State || s.Why != a.Why || s.Note == a.Note {
		t.Errorf("the row says %+v of an agent the report calls %q (%s), note %q", s, a.State, a.Why, a.Note)
	}
	blind := AgentStatus{Name: "a2", State: string(contract.Unknown), Why: "no list", shown: spec.ShownState{State: string(contract.Idle), Note: "n", Asks: "x", Since: time.Now()}}
	if s := blind.shownState(); *s != (spec.ShownState{State: string(contract.Unknown), Why: "no list"}) {
		t.Errorf("an agent whose list was not read is sent as %+v", s)
	}
}

// A turn begun while a round read its agent is shown working by the row that
// round sends, and the next round that read it since has its word again.
//
// What it costs when this fails: a round that ends as a turn begins shows
// "idle" over it, or an agent long done is shown working for good.
func TestATurnBegunAsItsAgentIsReadIsShownWorking(t *testing.T) {
	t.Parallel()
	kept := &keptShown{}
	b := &begunTurns{told: make(chan struct{}, 1), began: map[string]time.Time{}, open: map[string]time.Time{},
		put: func(context.Context, spec.EngineReadingPut) {}, rows: &agentrows.Shown{Rows: kept, Project: "acme"}}
	at := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	round := func(from time.Time, want contract.State) {
		t.Helper()
		idle := spec.AgentShown{Agent: "a1", State: &spec.ShownState{State: string(contract.Idle), Since: at.Add(-time.Hour)}}
		if err := b.show(t.Context(), []spec.AgentShown{idle}, from); err != nil {
			t.Fatal(err)
		}
		sent := kept.taken()
		if len(sent) != 1 || len(sent[0]) != 1 || sent[0][0].State.State != string(want) {
			t.Errorf("a round begun at %s sent %+v, want a1 %s", from, sent, want)
		}
	}
	b.heard(turn("a1", spec.SpoolTurnStart), at)
	round(at.Add(-time.Second), contract.Working)
	round(at.Add(time.Second), contract.Idle)
	b.heard(turn("a1", spec.SpoolTurnStart), at.Add(time.Minute))
	b.heard(turn("a1", spec.SpoolTurnEnd), at.Add(2*time.Minute))
	b.again(t.Context())
	if sent := kept.taken(); len(sent) != 0 {
		t.Errorf("a turn that ended before it was sent is sent as %+v", sent)
	}
}

// The reason an agent needs a person is what it waits on, or the guard that
// holds its start.
//
// What it costs when this fails: a row says an agent needs someone and not
// for what.
func TestANeedSaysWhy(t *testing.T) {
	t.Parallel()
	holding := func(string) (string, bool) { return "cap", true }
	waits := &spec.ShownState{State: string(contract.WaitingOnYou), Note: "permission prompt", Asks: "Bash: make"}
	for _, c := range []struct {
		name  string
		need  contract.Need
		state *spec.ShownState
		want  string
	}{
		{"nothing", "", waits, ""},
		{"a prompt", contract.NeedPermission, waits, "Bash: make"},
		{"a prompt that kept no call", contract.NeedPermission, &spec.ShownState{State: waits.State, Note: waits.Note}, waits.Note},
		{"a held start", contract.NeedGuard, &spec.ShownState{State: string(contract.Queued)}, observe.QueuedWhy("cap")},
	} {
		a := AgentStatus{Name: "a1"}
		if got := a.needWhy(c.need, c.state, holding); got != c.want {
			t.Errorf("%s: why %q, want %q", c.name, got, c.want)
		}
	}
	if got := (&AgentStatus{}).needWhy(contract.NeedStalled, &spec.ShownState{State: string(contract.Idle)}, holding); got == "" {
		t.Error("a stalled job's need says no why")
	}
}
