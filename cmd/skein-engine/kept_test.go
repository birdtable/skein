//go:build cgo

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/database/answer"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// asked is a fleet's store behind the Engine's client of it, and every
// message the client sent, by name.
type asked struct {
	db      *fleetDatabase
	machine *machineDatabase // askedMachine's, in place of db
	store   *store.Writer

	mu     sync.Mutex
	names  []string
	before func(name string) error // run before a message is answered, where set
	lose   func(name string) error // run once it is, where set: an error loses the answer
}

func askedFleet(t *testing.T) *asked {
	t.Helper()
	a, db := askedOf(t, fleetWriter(t))
	a.db = db.asFleet()
	return a
}

func askedMachine(t *testing.T) *asked {
	t.Helper()
	a, db := askedOf(t, machineWriter(t))
	a.machine = holdsProjects(isolate.TempDir(t), db)
	return a
}

func askedOf(t *testing.T, w *store.Writer) (*asked, *database) {
	t.Helper()
	a := &asked{store: w}
	db := wired(t, isolate.TempDir(t), t.Logf, func(m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		a.mu.Lock()
		a.names = append(a.names, m.Name)
		before, lose := a.before, a.lose
		a.mu.Unlock()
		if before != nil {
			if err := before(m.Name); err != nil {
				return spec.DatabaseAnswer{}, err
			}
		}
		out := answer.Message(context.WithoutCancel(t.Context()), w, m)
		if lose != nil {
			if err := lose(m.Name); err != nil {
				return spec.DatabaseAnswer{}, err
			}
		}
		return out, nil
	})
	ends(t, db)
	return a, db
}

// sent is what was sent since it was last asked.
func (a *asked) sent() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	names := a.names
	a.names = nil
	return names
}

func (a *asked) do(before func(string) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.before = before
}

func (a *asked) after(lose func(string) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lose = lose
}

// fleetOf writes n agents, each with a row of every kind held, and is their
// names.
func (a *asked) fleetOf(t *testing.T, n int) []string {
	t.Helper()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	names := make([]string, n)
	for i := range names {
		name := fmt.Sprintf("builder-%d", i+1)
		names[i] = name
		for _, err := range []error{
			a.db.PutBinding(ctx, spec.Binding{Project: "acme", Agent: name, SessionID: "s-" + name, PID: new(7), At: at}),
			a.db.PutLaunch(ctx, spec.Launch{Project: "acme", Agent: name, Session: "s-" + name, At: at}),
			a.db.PutConfig(ctx, spec.ConfigRow{Project: "acme", Agent: name, Kind: spec.ConfigEffective, Key: "aaaaaaaaaaa1",
				Body: json.RawMessage(`{"schema":1}`), At: at, Started: true}),
			a.db.HoldNote(ctx, spec.HeldNote{Project: "acme", Machine: "box", Agent: name, ID: "n-" + name, At: at, From: "hub", Text: "look"}),
			a.db.PutAgentState(ctx, spec.AgentState{Project: "acme", Agent: name, Machine: "box", State: spec.AgentRunning,
				Launcher: "tmux", Session: "s-" + name, Since: at, Seen: at}),
			a.db.ShowAgents(ctx, "acme", []spec.AgentShown{{Agent: name, State: &spec.ShownState{State: "busy", At: at}}}),
			a.db.PutHolds(ctx, []spec.StopHold{{Project: "acme", Agent: name, By: "hub", Reason: "parked", At: at}}, false),
			a.db.AddNotice(ctx, spec.Notice{Project: "acme", Ask: "a-" + name, Channel: "ntfy", To: "hub", Kind: "ask",
				Agent: name, Text: "look", State: spec.NoticeHeld, Due: at, Created: at}),
			a.db.PutQueued(ctx, spec.Queued{Project: "acme", Action: spec.QueueStart, Agent: name, Machine: "box", State: spec.QueueWaiting, CreatedAt: at}),
			a.db.HoldStart(ctx, spec.HostQueued{Project: "acme", Machine: "box", Agent: name, WaitsFor: spec.WaitsForMemory, Reason: "no room", Since: at}),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	a.sent()
	return names
}

// heldLists are the messages that read a list held, each by its table.
func heldLists() map[string]string {
	return map[string]string{
		spec.MovedBindings: "Bindings", spec.MovedAgentStates: "AgentStates", spec.MovedAgentShown: "AgentsShown",
		spec.MovedInbox: "FleetHeldNotes", spec.MovedLaunches: "Launches", spec.MovedConfigs: "StartedConfigs", spec.MovedHolds: "Holds",
		noticesHeld: "OpenNotices", queueHeld: "Queued", startsHeld: "HeldStarts",
	}
}

// queueReads are the lists only the Engine's own writes move.
type queueReads interface {
	OpenNotices(ctx context.Context, project string) ([]spec.Notice, error)
	Queued(ctx context.Context, project string) ([]spec.Queued, error)
	HeldStarts(ctx context.Context, project, machine string) ([]spec.HostQueued, error)
}

// queueAnswers is what db answers of those lists.
func queueAnswers(t *testing.T, db queueReads) (out []any) {
	t.Helper()
	say := func(v ...any) { out = append(out, v) }
	say(db.OpenNotices(t.Context(), "acme"))
	say(db.Queued(t.Context(), "acme"))
	say(db.HeldStarts(t.Context(), "acme", "box"))
	return out
}

// heldAnswers is what the fleet's database db answers about agents, asked of every
// list and of each agent by name.
func heldAnswers(t *testing.T, db interface {
	spec.BindingLister
	Binding(context.Context, string, string) (spec.Binding, error)
	AgentStates(context.Context, string) ([]spec.AgentState, error)
	AgentsShown(context.Context, string) ([]spec.AgentShown, error)
	FleetHeldNotes(context.Context, string, string) ([]spec.HeldNote, error)
	HeldNotes(context.Context, string, string, string) ([]spec.HeldNote, error)
	Launch(context.Context, string, string) (spec.Launch, bool, error)
	StartedConfig(context.Context, string, string) (spec.ConfigRow, error)
	Holds(context.Context, string) ([]spec.StopHold, error)
	queueReads
}, agents []string,
) (out []any) {
	t.Helper()
	ctx := t.Context()
	out = queueAnswers(t, db)
	say := func(v ...any) { out = append(out, v) }
	say(db.Bindings(ctx, "acme"))
	say(db.AgentStates(ctx, "acme"))
	say(db.AgentsShown(ctx, "acme"))
	say(db.FleetHeldNotes(ctx, "acme", "box"))
	say(db.Holds(ctx, "acme"))
	for _, a := range agents {
		say(db.Binding(ctx, "acme", a))
		say(db.HeldNotes(ctx, "acme", "box", a))
		say(db.Launch(ctx, "acme", a))
		say(db.StartedConfig(ctx, "acme", a))
	}
	return out
}

// Whatever the number of its agents, a fleet's lists are each asked for once,
// asks about one agent among them, what they come to is what the store
// answers, one that was never started included, and asked again nothing goes
// out until a commit moves a list, and then for that list alone.
//
// What it costs when this fails: a round asks skein-database about each agent
// in turn, so a fleet at rest keeps two programs awake, or a list a commit
// moved is read as it was before.
func TestAFleetsListsAreAskedForOnceWhateverItsSize(t *testing.T) {
	t.Parallel()
	for _, n := range []int{2, 9} {
		a := askedFleet(t)
		names := append(a.fleetOf(t, n), "never-started")
		got, sent := heldAnswers(t, a.db, names), a.sent()
		if want := heldAnswers(t, a.store, names); !reflect.DeepEqual(got, want) {
			t.Errorf("%d agents: held %+v\nstored %+v", n, got, want)
		}
		if want := slices.Sorted(maps.Values(heldLists())); !slices.Equal(slices.Sorted(slices.Values(sent)), want) {
			t.Errorf("%d agents: asked %v, want each list once: %v", n, sent, want)
		}
		for table, list := range heldLists() {
			heldAnswers(t, a.db, names)
			if again := a.sent(); len(again) != 0 {
				t.Errorf("%d agents: asked %v again with nothing moved", n, again)
			}
			a.db.Moved([]spec.Moved{{Project: "acme", Table: table}, {Project: "acme", Table: spec.MovedHostTimers}})
			heldAnswers(t, a.db, names)
			if after := a.sent(); !slices.Equal(after, []string{list}) {
				t.Errorf("%d agents: after %s moved it asked %v, want %s alone", n, table, after, list)
			}
		}
	}
}

// A caller may change what it was given: the next one reads the rows as they
// are stored.
//
// What it costs when this fails: one reader's change of a row is what every
// later decision is made by.
func TestWhatACallerChangesIsNotWhatIsHeld(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	a.fleetOf(t, 1)
	b, err := a.db.Binding(t.Context(), "acme", "builder-1")
	if err != nil {
		t.Fatal(err)
	}
	*b.PID = 9
	all, err := a.db.Holds(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	all[0].Reason = "changed"
	if got, _ := a.db.Binding(t.Context(), "acme", "builder-1"); got.PID == nil || *got.PID != 7 {
		t.Errorf("the binding held reads %+v", got)
	}
	if got, _ := a.db.Holds(t.Context(), "acme"); got[0].Reason != "parked" {
		t.Errorf("the hold held reads %+v", got[0])
	}
}

// Every write of a fleet's database drops, before its caller is answered,
// each held table its commit says it moved.
//
// What it costs when this fails: a command that stores a change and reads it
// back is told of the rows before, so a stopped agent is started again.
func TestAWriteDropsWhatItsCommitMovedBeforeItsCallerIsAnswered(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	var mu sync.Mutex
	moved := map[string]map[string]bool{} // the tables, by the write
	var writing string
	a.do(func(name string) error {
		if slices.Contains(spec.DatabaseWrites(), name) {
			mu.Lock()
			writing = name
			mu.Unlock()
		}
		return nil
	})
	a.store.Announce(func(all []spec.Moved) {
		mu.Lock()
		defer mu.Unlock()
		for _, m := range all {
			if moved[writing] == nil {
				moved[writing] = map[string]bool{}
			}
			moved[writing][m.Table] = true
		}
	})
	names := a.fleetOf(t, 2)
	everyRow(t, a.db)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)
	event := spec.SpoolEvent{ID: "e-1", Project: "acme", Agent: "builder-1", Session: "s-builder-1", Machine: "box", Kind: "turn_end", Src: "hook", TS: at}
	for what, err := range map[string]error{
		"a park's line": a.db.RecordLine(ctx, "acme", []byte(`{"project":"acme","machine":"box","agent":"builder-1","action":"park","at":"2026-01-03T03:04:05Z"}`)),
		"an event":      a.db.PutEvent(ctx, event, nil),
		"a round": a.db.PutAgentRound(ctx, spec.AgentRound{Project: "acme", Machine: "box", Rows: []spec.AgentState{{Project: "acme",
			Agent: "builder-2", Machine: "box", State: spec.AgentStopped, Launcher: "tmux", Since: at, Seen: at}}}),
		"a note that answers an ask": a.db.HoldNote(ctx, spec.HeldNote{Project: "acme", Machine: "box", Agent: "builder-1", ID: "n-answer", At: at,
			From: "hub", Text: "yes", Decides: "a-builder-1"}),
		"a session's end": a.db.EndSession(ctx, "acme", "builder-1", "s-builder-1", at),
		"a decision":      a.db.PutDecision(ctx, spec.Decision{ID: "d-1", Project: "acme", Machine: "box", Agent: "builder-1", Outcome: spec.DecisionAllow, Asked: at, Decided: at}, nil),
		"a rename":        a.db.MoveBinding(ctx, "acme", "builder-1", "builder-3"),
		"its configs":     a.db.MoveConfigs(ctx, "acme", "builder-1", "builder-3"),
	} {
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := a.db.ReleaseHolds(ctx, "acme", names, spec.ReleaseNamed); err != nil {
		t.Error(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(moved) < 8 {
		t.Fatalf("only %v moved anything", moved)
	}
	for write, tables := range moved {
		k := &kept{}
		k.bindings.rows, k.agents.rows, k.shown.rows = map[string][]spec.Binding{}, map[string][]spec.AgentState{}, map[string][]spec.AgentShown{}
		k.notes.rows, k.launches.rows = map[string][]spec.HeldNote{}, map[string][]spec.Launch{}
		k.configs.rows, k.holds.rows = map[string][]spec.ConfigRow{}, map[string][]spec.StopHold{}
		k.ledger.tails = map[string]tail{}
		k.hooks.rows, k.ends.rows = map[string][]hooksRead{}, map[string][]spec.EventCursor{}
		k.counts.rows, k.kinds.rows = map[string][]int{}, map[string][]eventsRead{}
		k.tables().tried(movedBy, write, spec.DatabaseAnswer{})
		for table, held := range map[string]bool{
			spec.MovedBindings: k.bindings.rows != nil, spec.MovedAgentStates: k.agents.rows != nil, spec.MovedAgentShown: k.shown.rows != nil,
			spec.MovedInbox: k.notes.rows != nil, spec.MovedLaunches: k.launches.rows != nil, spec.MovedConfigs: k.configs.rows != nil,
			spec.MovedHolds: k.holds.rows != nil, spec.MovedLedger: k.ledger.tails != nil,
			spec.MovedEvents: k.hooks.rows != nil || k.ends.rows != nil || k.counts.rows != nil || k.kinds.rows != nil,
		} {
			if tables[table] && held {
				t.Errorf("%s moved %s, and what was held of it is held still", write, table)
			}
		}
	}
}

// A database reopened after a restore holds nothing of the one before, and a
// write the table of writes does not name drops all that is held.
//
// What it costs when this fails: a tool call is judged by a binding of the
// database a restore has just replaced.
func TestNothingIsHeldAcrossARestore(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	names := a.fleetOf(t, 2)
	for what, drop := range map[string]func(){
		"a restore": a.db.Reopen, "a write it does not know": func() { a.db.tried("PutSomethingNew", spec.DatabaseAnswer{}) },
	} {
		heldAnswers(t, a.db, names)
		a.sent()
		drop()
		heldAnswers(t, a.db, names)
		if sent := a.sent(); len(sent) != len(heldLists()) {
			t.Errorf("after %s it asked %v, want every list", what, sent)
		}
	}
}

// A fleet's database whose close left a write waiting holds nothing when it is
// opened again, whatever was read of it since, and a restore seen while no
// open has it drops what is held of it too.
//
// What it costs when this fails: a fleet let go while skein-database was away
// goes on, once it is opened again, with the bindings and holds of a database
// that a restore has replaced.
func TestNothingIsHeldAcrossACloseThatLeftWrites(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	synctest.Test(t, func(t *testing.T) {
		var asks atomic.Int32
		d := wired(t, state, t.Logf, func(m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			if m.Name != "Holds" {
				return spec.DatabaseAnswer{}, spec.ErrDatabaseDown
			}
			asks.Add(1)
			return spec.DatabaseAnswer{Results: []json.RawMessage{json.RawMessage(`[{"project":"acme","agent":"hub"}]`)}}, nil
		})
		defer d.stop()
		db := d.asFleet()
		go func() { _, _ = d.q.Send(t.Context(), aWrite()) }()
		synctest.Wait()
		for _, after := range []struct {
			what string
			do   func()
		}{
			{"a close that left a write", func() {
				if err := db.Close(); err == nil {
					t.Error("a close with a write waiting said all were confirmed")
				}
			}},
			{"a restore while no open has it", d.wasReplaced},
			{"the next open", func() {
				if d.asFleet() != db {
					t.Error("the open has another client than the one whose write waits")
				}
			}},
		} {
			for range 2 { // the second is held
				if got, err := db.Holds(t.Context(), "acme"); err != nil || len(got) != 1 {
					t.Fatalf("holds %v, %v", got, err)
				}
			}
			asks.Store(0)
			after.do()
			if _, err := db.Holds(t.Context(), "acme"); err != nil || asks.Load() != 1 {
				t.Errorf("after %s the holds were asked for %d times (%v), want once more", after.what, asks.Load(), err)
			}
		}
	})
}

// Rows a commit moved while they were read are given to who asked and not
// held, and neither is a failure.
//
// What it costs when this fails: rows as they were before a commit are held
// after it, until the next one, or one failure to read is told to everyone.
func TestRowsMovedWhileReadAndFailuresAreNotHeld(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	a.fleetOf(t, 1)
	ctx := t.Context()
	a.do(func(string) error {
		a.db.Moved([]spec.Moved{{Project: "acme", Table: spec.MovedHolds}})
		return nil
	})
	for range 2 {
		if got, err := a.db.Holds(ctx, "acme"); err != nil || len(got) != 1 {
			t.Fatalf("holds %v, %v", got, err)
		}
	}
	if sent := a.sent(); len(sent) != 2 {
		t.Errorf("rows moved while they were read: asked %v, want both times", sent)
	}
	failed := errors.New("no answer")
	a.do(func(string) error { return failed })
	if _, _, err := a.db.Launch(ctx, "acme", "builder-1"); !errors.Is(err, failed) {
		t.Errorf("a launch that can't be read: %v, want %v", err, failed)
	}
	a.do(nil)
	if _, ok, err := a.db.Launch(ctx, "acme", "builder-1"); err != nil || !ok {
		t.Errorf("after a failure: %v, %v, want the launch", ok, err)
	}
}

// Each write of the notices, the queue and the held starts is in what the
// next read answers, though no stream tells of it, and moves its own list
// alone.
//
// What it costs when this fails: a round acts on a queue as it was before its
// own write, so a start that waits is made twice or never, or a notice that
// was closed is sent again.
func TestAWriteOfTheQueueIsReadAtOnce(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	a.fleetOf(t, 2)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)
	notice := spec.Notice{Project: "acme", Ask: "a-builder-1", Channel: "ntfy", To: "hub", Kind: "ask",
		Agent: "builder-1", Text: "look", State: spec.NoticeClosed, Due: at, Closed: at, Created: at}
	more := notice
	more.Ask, more.State, more.Closed = "a-more", spec.NoticeHeld, time.Time{}
	for _, w := range []struct {
		name, asks string
		do         func() error
	}{
		{"AddNotice", "OpenNotices", func() error { return a.db.AddNotice(ctx, more) }},
		{"PutNotice", "OpenNotices", func() error { return a.db.PutNotice(ctx, notice) }},
		{"PutQueued", "Queued", func() error {
			return a.db.PutQueued(ctx, spec.Queued{Project: "acme", Action: spec.QueueStart, Agent: "hub", Machine: "box", State: spec.QueueWaiting, CreatedAt: at})
		}},
		{"HoldQueued", "Queued", func() error { return a.db.HoldQueued(ctx, "acme", "builder-1", "box") }},
		{"DoneQueued", "Queued", func() error { return a.db.DoneQueued(ctx, "acme", "builder-1") }},
		{"HoldStart", "HeldStarts", func() error {
			return a.db.HoldStart(ctx, spec.HostQueued{Project: "acme", Machine: "box", Agent: "hub", WaitsFor: spec.WaitsForPlace, Reason: "full", Since: at})
		}},
		{"DropStart", "HeldStarts", func() error { return a.db.DropStart(ctx, "acme", "box", "builder-1") }},
	} {
		was := queueAnswers(t, a.db)
		a.sent()
		if err := w.do(); err != nil {
			t.Fatalf("%s: %v", w.name, err)
		}
		got, sent := queueAnswers(t, a.db), a.sent()
		if want := queueAnswers(t, a.store); !reflect.DeepEqual(got, want) {
			t.Errorf("after %s: held %+v\nstored %+v", w.name, got, want)
		}
		if reflect.DeepEqual(got, was) {
			t.Errorf("%s changed nothing, so it proves nothing", w.name)
		}
		if want := []string{w.name, w.asks}; !slices.Equal(sent, want) {
			t.Errorf("after %s: sent %v, want %v", w.name, sent, want)
		}
	}
}

// machineAnswers is what the machine's database db answers of its lists held.
func machineAnswers(t *testing.T, db interface {
	spec.ProjectRows
	FleetList() spec.FleetList
	RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error)
	UpkeepSettings(ctx context.Context) ([]spec.UpkeepSettings, error)
},
) (out []any) {
	t.Helper()
	ctx := t.Context()
	say := func(v ...any) { out = append(out, v) }
	say(db.Projects(ctx))
	say(db.FleetList().Read(ctx))
	say(db.RoomHeld(ctx, "box"))
	say(db.UpkeepSettings(ctx))
	return out
}

// The machine's lists are each asked for once, then again only after a write
// that may have moved them or a restore, and what is held of them is what the
// store answers.
//
// What it costs when this fails: the Engine asks for the list of its fleets
// all day with nothing running, or a start counts a room that another start
// has just taken, so the machine runs out of memory.
func TestTheMachinesListsAreAskedForAgainOnlyOnceMoved(t *testing.T) {
	t.Parallel()
	a := askedMachine(t)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)
	room := spec.RoomHolding{Machine: "box", Resource: spec.RoomMemory, Holder: "acme/hub", Project: "acme", Amount: 1, Since: at}
	fleet := spec.Fleet{Name: "acme", File: "/acme/skein.toml", Env: map[string]string{"ACME_REGION": "north"}}
	all := []string{"Projects", "FleetList", "RoomHeld", "UpkeepSettings"}
	machineAnswers(t, a.machine)
	if sent := a.sent(); !slices.Equal(sent, all) {
		t.Fatalf("asked %v, want %v", sent, all)
	}
	for _, w := range []struct {
		name string
		asks []string
		do   func() error
	}{
		{"PutProject", all[:1], func() error {
			return a.machine.PutProject(ctx, spec.ProjectEntry{Name: "acme", File: "/acme/skein.toml", Registered: at})
		}},
		{"HandFleet", all[1:2], func() error { _, err := a.machine.FleetList().Hand(ctx, fleet); return err }},
		{"HoldRoom", all[2:3], func() error { return a.machine.HoldRoom(ctx, room) }},
		{"ShowSlots", all[2:3], func() error {
			return a.machine.ShowSlots(ctx, "box", []spec.RoomHolding{{Machine: "box", Resource: spec.RoomJobSlot, Holder: "check", Amount: 2, Since: at,
				Slot: spec.RoomSlot{Queue: "check", Number: spec.SlotWaits}}})
		}},
		{"PutUpkeepSettings", all[3:], func() error {
			return a.machine.PutUpkeepSettings(ctx, spec.UpkeepSettings{Database: spec.MachineDatabaseName, SetAt: at, Sweep: spec.SweepRule{KeepDays: 30, From: "machine.toml", Every: time.Hour}})
		}},
		{"PutMachineEvents", nil, func() error {
			return a.machine.PutMachineEvents(ctx, []spec.SpoolEvent{{ID: "m-1", TS: at, Kind: "cli.run.start", Src: "cli", Machine: "box"}})
		}},
		{"ReleaseRoom", all[2:3], func() error { return a.machine.ReleaseRoom(ctx, "box", spec.RoomMemory, "acme/hub") }},
		{"TakeFleet", all[1:2], func() error { _, err := a.machine.FleetList().Take(ctx, "acme"); return err }},
		{"ForgetProject", all[:1], func() error { _, err := a.machine.ForgetProject(ctx, "acme"); return err }},
	} {
		was := machineAnswers(t, a.machine)
		a.sent()
		if err := w.do(); err != nil {
			t.Fatalf("%s: %v", w.name, err)
		}
		got, sent := machineAnswers(t, a.machine), a.sent()
		if want := machineAnswers(t, a.store); !reflect.DeepEqual(got, want) {
			t.Errorf("after %s: held %+v\nstored %+v", w.name, got, want)
		}
		if moved := !reflect.DeepEqual(got, was); moved != (w.asks != nil) {
			t.Errorf("%s moved what is held: %v", w.name, moved)
		}
		if want := append([]string{w.name}, w.asks...); !slices.Equal(sent, want) {
			t.Errorf("after %s: sent %v, want %v", w.name, sent, want)
		}
	}
	a.machine.Reopen()
	machineAnswers(t, a.machine)
	if sent := a.sent(); !slices.Equal(sent, all) {
		t.Errorf("after a restore it asked %v, want %v", sent, all)
	}
}

// A reader may change a fleet's environment as it was given it.
//
// What it costs when this fails: a loop started later runs with what an
// earlier reader made of its environment.
func TestAFleetsEnvironmentIsItsReadersOwn(t *testing.T) {
	t.Parallel()
	a := askedMachine(t)
	list := a.machine.FleetList()
	if _, err := list.Hand(t.Context(), spec.Fleet{Name: "acme", File: "/acme/skein.toml", Env: map[string]string{"ACME_REGION": "north"}}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := list.Read(t.Context())
		if err != nil || len(got) != 1 || got[0].Env["ACME_REGION"] != "north" {
			t.Fatalf("the list is %+v (%v), want acme in the north", got, err)
		}
		got[0].Env["ACME_REGION"] = "south"
	}
}
