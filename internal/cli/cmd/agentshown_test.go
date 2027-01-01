package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// keptShown records what a worker sends of what is shown of its agents.
type keptShown struct {
	mu   sync.Mutex
	sent [][]spec.AgentShown
	rows []spec.AgentShown // what the Engine held before
	gone []string
}

func (k *keptShown) ShowAgents(_ context.Context, _ string, shown []spec.AgentShown) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sent = append(k.sent, slices.Clone(shown))
	return nil
}

func (k *keptShown) AgentsShown(context.Context, string) ([]spec.AgentShown, error) {
	return k.rows, nil
}

func (k *keptShown) DropShown(_ context.Context, _ string, agents []string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.gone = append(k.gone, agents...)
	return nil
}

// taken is the messages sent since it was last asked.
func (k *keptShown) taken() [][]spec.AgentShown {
	k.mu.Lock()
	defer k.mu.Unlock()
	was := k.sent
	k.sent = nil
	return was
}

// awaitSent is the messages sent once there are n of them, or those there are
// after 20 seconds.
func (k *keptShown) awaitSent(n int) [][]spec.AgentShown {
	var all [][]spec.AgentShown
	for end := time.Now().Add(20 * time.Second); len(all) < n && time.Now().Before(end); time.Sleep(5 * time.Millisecond) { //nolint:forbidigo // sleep-polls: a real worker's send, which signals nothing
		all = append(all, k.taken()...)
	}
	return all
}

// firstRound fails unless sent is one message of ten idle agents, then one of
// the work in as many folders as one round leaves to be read at most.
func firstRound(t *testing.T, sent [][]spec.AgentShown) {
	t.Helper()
	if len(sent) != 2 || len(sent[0]) != 10 {
		t.Errorf("the first round sent %d messages, want one of ten agents and one of their work: %+v", len(sent), sent)
		return
	}
	folders := 0
	for _, a := range sent[1] {
		if a.Work == nil || a.State != nil {
			t.Errorf("after the round, %s is sent as %+v, want its work alone", a.Agent, a)
			continue
		}
		folders++
		if a.Work.Dirty == nil || *a.Work.Dirty != 0 || a.Work.Unpushed == nil || *a.Work.Unpushed != 0 {
			t.Errorf("%s's clean, pushed folder is sent as %+v", a.Agent, a.Work)
		}
	}
	for _, a := range sent[0] {
		if a.Work != nil {
			t.Errorf("the round sent %s's work, which it waited on git for", a.Agent)
		}
		if a.State == nil || a.State.State != string(contract.Idle) || a.Context == nil || a.Context.Used != nil || a.Context.Why == "" || a.Need == nil || a.Need.Need != "" {
			t.Errorf("%s is sent as %+v, want it idle, its context unread with a why, and needing nothing", a.Agent, a)
		}
	}
	if folders != workAnew {
		t.Errorf("the first round read %d folders, want %d", folders, workAnew)
	}
}

// A worker's first round sends every agent's row in one message. A turn's
// start sends its agent's alone, with no round, and the round an agent's
// event wakes sends that agent's alone. The unsaved work of each goes right
// after its round, in a message of its own.
//
// What it costs when this fails: one agent's event writes the whole fleet's
// rows, or a screen calls an agent idle after it was given work.
func TestARoundSendsTheRowsOfTheAgentsThatMoved(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := tenRunning(t)
	kept := &keptShown{rows: []spec.AgentShown{{Agent: "a4"}, {Agent: "gone"}}}
	swap(t, &EngineShown, func(string) spec.ShownAgents { return kept })
	var last [][]spec.AgentShown
	why, _, _ := eventRound(t, p, func(moves chan<- spec.Moved) {
		firstRound(t, kept.awaitSent(2))
		if err := os.WriteFile(filepath.Join(p.home, "agents", "a9", "new.txt"), []byte("new"), 0o600); err != nil {
			t.Fatal(err)
		}
		moves <- turn("a3", spec.SpoolTurnStart)
		begun := kept.awaitSent(1)
		if len(begun) != 1 || len(begun[0]) != 1 || begun[0][0].Agent != "a3" || begun[0][0].State.State != string(contract.Working) {
			t.Errorf("a3's turn start sent %+v, want a3 alone, working", begun)
		}
		p.sessions(t, func(list []map[string]any) []map[string]any {
			for _, s := range list {
				if s["name"] == "a9" {
					s["status"], s["waitingFor"] = "waiting", "permission prompt"
				}
			}
			return list
		})
		moves <- turn("a9", spec.SpoolTurnEnd)
		last = kept.awaitSent(2)
	})
	if why != "changed: the session of a9, turn.end" {
		t.Errorf("the next round ran for %q", why)
	}
	if !slices.Equal(kept.gone, []string{"gone"}) {
		t.Errorf("the rounds dropped the rows of %v, want of the one agent the roster does not name", kept.gone)
	}
	if len(last) != 2 || len(last[0]) != 1 || len(last[1]) != 1 || last[1][0].Agent != "a9" || last[0][0].Agent != "a9" || last[0][0].State.State != string(contract.WaitingOnYou) {
		t.Fatalf("the round of a9 sent %+v, want a9 alone, waiting, then its work", last)
	}
	if s := last[0][0].State; !strings.Contains(s.Note, "permission prompt") {
		t.Errorf("a9 is sent as %+v, with nothing of what it waits on", s)
	}
	if w := last[1][0].Work; w == nil || w.Dirty == nil || *w.Dirty != 1 || w.Why == "" {
		t.Errorf("a9's turn ended with a file not committed, and its work is sent as %+v", w)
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
	b := &begunTurns{told: make(chan struct{}, 1), began: map[string]time.Time{}, open: map[string]time.Time{}, saved: map[string]bool{},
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

// An agent's folder is read once after each turn's end, and once when a
// worker first sees it at rest; never on a clock, nor while its first turn
// runs.
//
// What it costs when this fails: each round reads every idle agent's folder,
// about seven programs each, or work left unsaved is not shown.
func TestUnsavedWorkIsReadOnceATurn(t *testing.T) {
	t.Parallel()
	b := &begunTurns{told: make(chan struct{}, 1), began: map[string]time.Time{}, open: map[string]time.Time{}, saved: map[string]bool{}, down: map[string]int{}, rows: &agentrows.Shown{}}
	idle, working := string(contract.Idle), string(contract.Working)
	due := func(what, state string, want bool) {
		t.Helper()
		if got := b.workDue("a1", state); got != want {
			t.Errorf("%s: due is %v, want %v", what, got, want)
		}
	}
	due("never started", string(contract.NotStarted), false)
	due("in a turn when first seen", working, false)
	due("first at rest", idle, true)
	due("the next round", idle, false)
	b.heard(turn("a1", spec.SpoolTurnStart), time.Now())
	due("in its next turn", working, false)
	b.heard(turn("a1", spec.SpoolTurnEnd), time.Now())
	due("its turn over, background work on", working, true)
	due("the round after", idle, false)
	b.rows.Rows = &keptShown{}
	keep := func(roster ...string) {
		t.Helper()
		if err := b.keep(t.Context(), roster); err != nil {
			t.Fatal(err)
		}
	}
	keep()
	due("a roster of nobody", idle, false)
	keep("a2")
	keep("a1", "a2")
	due("out of the roster and back", idle, true)
}

// A folder no git holds is not read as clean.
//
// What it costs when this fails: its row is refused for a count with no
// reason, and says nothing.
func TestWorkNotReadSaysWhy(t *testing.T) {
	t.Parallel()
	if err := (spec.AgentShown{Agent: "a1", Work: shownWork("", spec.Settled{})}).Check(); err != nil {
		t.Error(err)
	}
	none := 0
	if w := shownWork("", spec.Settled{Dirty: &none, Unpushed: &none}); w.Why != "" {
		t.Errorf("a clean folder says why: %q", w.Why)
	}
}

// What a stop read of an agent's folder goes to that agent's row as it was
// read, in one message, though the stop's own time is up.
//
// What it costs when this fails: a stop refused over unsaved work leaves the
// row saying what the last turn's end left, and the screen says clean.
func TestAStopsReadingGoesToTheRow(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineShown
	kept := &keptShown{}
	swap(t, &EngineShown, func(string) spec.ShownAgents { return kept })
	fl := &crew{Roster: &roster.Formation{Project: "acme"}}
	over, cancel := context.WithCancel(t.Context())
	cancel()
	dirty, none := 1, 0
	standing{fl}.Found(over, "a1", "1 file is changed", spec.Settled{Dirty: &dirty, Unpushed: &none})
	sent := kept.taken()
	if len(sent) != 1 || len(sent[0]) != 1 || sent[0][0].Agent != "a1" {
		t.Fatalf("a stop's reading sent %+v, want one message of a1 alone", sent)
	}
	if w := sent[0][0].Work; w == nil || w.Dirty == nil || *w.Dirty != 1 || w.Unpushed == nil || *w.Unpushed != 0 || w.Why != "1 file is changed" {
		t.Errorf("the stop's reading is sent as %+v, want what it read", w)
	}
}
