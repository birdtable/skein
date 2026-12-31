//go:build cgo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/answer"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// asks are what both ways to a database can be asked, the Go calls and the
// messages.
type asks interface {
	bindingAsks
	fleetAsks
	launchAsks
	spec.InstanceLister
	spec.WaitRecord
	spec.ProbeRecord
	spec.HostTimers
	spec.EngineRuns
}

// launchAsks are what a fleet's starts launched and with which config.
type launchAsks interface {
	spec.LaunchRows
	spec.LaunchLister
	spec.ConfigRows
	spec.StartedConfigLister
}

// fleetRows are the writes of a fleet's rows, and what reads them back.
type fleetRows interface {
	agentAsks
	queueAsks
	noteAsks
}

type agentAsks interface {
	PutAgentState(context.Context, spec.AgentState) error
	SeeAgent(context.Context, string, string, string, time.Time) error
	AgentStates(context.Context, string) ([]spec.AgentState, error)
	ShowAgents(context.Context, string, []spec.AgentShown) error
	DropShown(context.Context, string, []string) error
	AgentsShown(context.Context, string) ([]spec.AgentShown, error)
	PutOrchestrator(context.Context, spec.Orchestrator) error
	PutAppLook(context.Context, string, time.Time) error
	AppLooked(context.Context, string) (time.Time, error)
	givenAsks
}

type givenAsks interface {
	PutGiven(context.Context, string, string, spec.Given) error
	LastGiven(context.Context, string) (spec.Given, error)
}

type queueAsks interface {
	spec.QueueRows
	HoldQueued(context.Context, string, string, string) error
	DoneQueued(context.Context, string, string) error
	HoldStart(context.Context, spec.HostQueued) error
	HeldStarts(context.Context, string, string) ([]spec.HostQueued, error)
	PutAnchor(context.Context, spec.AnchorRow) error
	Anchors(context.Context, string) ([]spec.AnchorRow, error)
	PutHolds(context.Context, []spec.StopHold, bool) error
	Holds(context.Context, string) ([]spec.StopHold, error)
}

type noteAsks interface {
	HoldNote(context.Context, spec.HeldNote) error
	HandNotes(context.Context, string, string, string, []string, time.Time) error
	DropNotes(context.Context, string, string, string, spec.LetGo) error
	HeldNotes(context.Context, string, string, string) ([]spec.HeldNote, error)
	HoldMessage(context.Context, spec.HostMessage, string) error
	PutNotice(context.Context, spec.Notice) error
	OpenNotices(context.Context, string) ([]spec.Notice, error)
}

type bindingAsks interface {
	PutBinding(context.Context, spec.Binding) error
	Binding(context.Context, string, string) (spec.Binding, error)
	spec.BindingLister
}

type fleetAsks interface {
	Projects(context.Context) ([]spec.ProjectEntry, error)
	PutProject(context.Context, spec.ProjectEntry) error
	LedgerLines(context.Context, string, io.Writer) error
	Report(context.Context, spec.ReportAsk) ([]spec.ReportAgent, error)
}

// The same asks come to the same over the Go calls and over the messages.
//
// What it costs when this fails: the Engine reads something else from
// skein-database than it did from the store in its own process.
func TestTheMessagesComeToWhatTheCallsDo(t *testing.T) {
	t.Parallel()
	open := func() *store.Writer {
		w, err := store.OpenWriter(t.Context(), filepath.Join(isolate.TempDir(t), "db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	}
	direct, behind := open(), open()
	client := databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		return answer.Message(ctx, behind, m), nil
	}, "run-1")
	want, got := everyAsk(t, direct), everyAsk(t, client)
	for i := range want {
		if !reflect.DeepEqual(want[i], got[i]) {
			t.Errorf("ask %d: by call %+v, by message %+v", i, want[i], got[i])
		}
	}
}

// The writes of a fleet's rows come to the same over the Go calls and over
// the messages.
//
// What it costs when this fails: the Engine's agents, queue, notes or holds
// are kept differently by skein-database than by the store in its own process.
func TestAFleetsWritesComeToWhatTheCallsDo(t *testing.T) {
	t.Parallel()
	open := func() *store.Writer {
		w, err := store.OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	}
	behind := open()
	client := databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		return answer.Message(ctx, behind, m), nil
	}, "run-1")
	want, got := everyRow(t, open()), everyRow(t, client)
	for i := range want {
		if !reflect.DeepEqual(want[i], got[i]) {
			t.Errorf("ask %d: by call %+v, by message %+v", i, want[i], got[i])
		}
	}
}

// A database answers every message, by its name.
//
// What it costs when this fails: the client sends a message the database
// has no method for, and the Engine learns it at the first use.
func TestADatabaseAnswersEveryMessage(t *testing.T) {
	t.Parallel()
	w, err := store.OpenWriter(t.Context(), filepath.Join(isolate.TempDir(t), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	for _, name := range append(spec.DatabaseReads(), spec.DatabaseWrites()...) {
		a := answer.Message(t.Context(), w, spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: name})
		if a.Refused != nil && strings.Contains(a.Refused.Text, "does not answer") {
			t.Errorf("%s: %s", name, a.Refused.Text)
		}
	}
}

// A write sent again, after its answer was lost, is stored once.
//
// What it costs when this fails: a resend writes an old row over a newer one,
// or brings back a row that was removed since.
func TestAWriteSentTwiceIsStoredOnce(t *testing.T) {
	t.Parallel()
	w, err := store.OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	var sent []spec.DatabaseMessage
	client := databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		sent = append(sent, m)
		return answer.Message(ctx, w, m), nil
	}, "run-1")
	wait := spec.Wait{Agent: "hub", Repo: "acme/tidy", Ref: "main",
		Since: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Until: time.Date(2026, 1, 2, 4, 4, 5, 0, time.UTC)}
	if err := client.PutWait(t.Context(), "acme", wait); err != nil {
		t.Fatal(err)
	}
	if err := client.RemoveWait(t.Context(), "acme", wait); err != nil {
		t.Fatal(err)
	}
	if a := answer.Message(t.Context(), w, sent[0]); a.Refused != nil {
		t.Fatalf("the put sent again: %+v", a.Refused)
	}
	left, err := w.Waits(t.Context(), "acme")
	if err != nil || len(left) != 0 {
		t.Errorf("the put sent again left %+v (%v), want none: it was stored before the remove", left, err)
	}
	// the same words as a message of their own are a write of their own
	if err := client.PutWait(t.Context(), "acme", wait); err != nil {
		t.Fatal(err)
	}
	if left, err = w.Waits(t.Context(), "acme"); err != nil || len(left) != 1 {
		t.Errorf("a new put left %+v (%v), want the one wait", left, err)
	}
}

// everyAsk writes a row of each kind and reads it back, and is what each ask
// answered.
func everyAsk(t *testing.T, db asks) (out []any) {
	t.Helper()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	say := func(v ...any) {
		for i, x := range v {
			if err, ok := x.(error); ok {
				v[i] = err.Error()
				if errors.Is(err, spec.ErrNoBinding) {
					v[i] = "no binding: " + err.Error()
				}
			}
		}
		out = append(out, v)
	}
	// none yet, and a row the record refuses
	say(db.Binding(ctx, "acme", "hub"))
	say(db.PutBinding(ctx, spec.Binding{}))
	say(db.PutBinding(ctx, spec.Binding{Project: "acme", Agent: "hub", SessionID: "s-1", At: at}))
	say(db.Binding(ctx, "acme", "hub"))
	say(db.Bindings(ctx, "acme"))
	wait := spec.Wait{Agent: "hub", Repo: "acme/web", Ref: "a1", Since: at}
	say(db.PutWait(ctx, "acme", wait))
	say(db.Waits(ctx, "acme"))
	say(db.RemoveWait(ctx, "acme", wait))
	say(db.Waits(ctx, "acme"))
	say(db.PutLaunch(ctx, spec.Launch{Project: "acme", Agent: "hub", Session: "s-1", At: at}))
	say(db.Launch(ctx, "acme", "hub"))
	say(db.Launch(ctx, "acme", "none"))
	say(db.Launches(ctx, "acme"))
	say(db.PutConfig(ctx, spec.ConfigRow{Project: "acme", Agent: "hub", Kind: spec.ConfigEffective, Key: "aaaaaaaaaaa1",
		Body: json.RawMessage(`{"schema":1}`), At: at, Started: true, Flags: []string{"--model"}}))
	say(db.StartedConfigs(ctx, "acme"))
	say(db.PutInstance(ctx, spec.Instance{Project: "acme", Name: "builder-2", Kind: "builder", At: at}))
	say(db.Instance(ctx, "acme", "builder-2"))
	say(db.Instances(ctx, "acme"))
	say(db.PutProject(ctx, spec.ProjectEntry{Name: "acme", File: "relative"}))
	say(db.Projects(ctx))
	say(db.PutEngineRun(ctx, spec.EngineRun{}))
	say(db.RunsOfEngine(ctx, "box"))
	say(db.PutProbe(ctx, "acme", spec.ProbeState{}))
	say(db.Probes(ctx, "acme"))
	say(db.HostTimers(ctx, "acme", "box"))
	say(db.DropHostTimer(ctx, "acme", "box", "hub", "wake", "a1"))
	var ledger bytes.Buffer
	say(db.LedgerLines(ctx, "box", &ledger))
	say(ledger.String())
	say(db.Report(ctx, spec.ReportAsk{}))
	return out
}

// everyRow writes a row of each kind of a fleet's and reads it back, and is
// what each ask answered.
func everyRow(t *testing.T, db fleetRows) (out []any) {
	t.Helper()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	say := func(v ...any) {
		for i, x := range v {
			if err, ok := x.(error); ok {
				v[i] = err.Error()
			}
		}
		out = append(out, v)
	}
	agentRows(ctx, db, at, say)
	queueRows(ctx, db, at, say)
	noteRows(ctx, db, at, say)
	return out
}

func agentRows(ctx context.Context, db agentAsks, at time.Time, say func(...any)) {
	say(db.PutAgentState(ctx, spec.AgentState{}))
	say(db.PutAgentState(ctx, spec.AgentState{Project: "acme", Agent: "hub", Machine: "box", State: spec.AgentRunning,
		Launcher: "tmux", Session: "s-1", Since: at, Seen: at}))
	say(db.SeeAgent(ctx, "acme", "box", "hub", at.Add(time.Minute)))
	say(db.AgentStates(ctx, "acme"))
	say(db.ShowAgents(ctx, "acme", []spec.AgentShown{{Agent: "hub", State: &spec.ShownState{State: "busy", At: at}}}))
	shown, err := db.AgentsShown(ctx, "acme")
	for _, s := range shown {
		s.State.At = time.Time{} // the writer stamps it by its own clock
	}
	say(shown, err)
	say(db.DropShown(ctx, "acme", []string{"hub"}))
	say(db.AgentsShown(ctx, "acme"))
	say(db.PutOrchestrator(ctx, spec.Orchestrator{}))
	say(db.PutOrchestrator(ctx, spec.Orchestrator{Project: "acme", Place: spec.PlaceMachine, Machine: "box", Since: at, Protocol: 1}))
	say(db.PutAppLook(ctx, "acme", at))
	say(db.PutAppLook(ctx, "acme", at.Add(-time.Hour)))
	say(db.AppLooked(ctx, "acme"))
	say(db.PutGiven(ctx, "acme", "box", spec.Given{Limits: []spec.GivenLimit{{Name: "cap", Amount: 3, At: at}}}))
	say(db.LastGiven(ctx, "acme"))
}

func queueRows(ctx context.Context, db queueAsks, at time.Time, say func(...any)) {
	say(db.PutQueued(ctx, spec.Queued{Project: "acme", Action: "start", Agent: "hub", Machine: "box",
		State: spec.QueueWaiting, CreatedAt: at}))
	say(db.HoldQueued(ctx, "acme", "hub", "box"))
	say(db.Queued(ctx, "acme"))
	say(db.DoneQueued(ctx, "acme", "hub"))
	say(db.Queued(ctx, "acme"))
	say(db.HoldStart(ctx, spec.HostQueued{Project: "acme", Machine: "box", Agent: "hub",
		WaitsFor: spec.WaitsForMemory, Reason: "no room", Since: at}))
	say(db.HeldStarts(ctx, "acme", "box"))
	say(db.PutAnchor(ctx, spec.AnchorRow{Machine: "box", At: at, Kind: "file", Receipt: "r", Head: spec.Head{Seq: 1, Hash: "ab"}}))
	say(db.Anchors(ctx, "box"))
	say(db.PutHolds(ctx, []spec.StopHold{{Project: "acme", Agent: "hub", By: "lead", Reason: "parked", At: at}}, false))
	say(db.Holds(ctx, "acme"))
}

func noteRows(ctx context.Context, db noteAsks, at time.Time, say func(...any)) {
	note := spec.HeldNote{Project: "acme", Machine: "box", Agent: "hub",
		ID: "n-1", At: at, From: "lead", Text: "look"}
	say(db.HoldNote(ctx, note))
	say(db.HandNotes(ctx, "acme", "box", "hub", []string{"n-1"}, at))
	held, err := db.HeldNotes(ctx, "acme", "box", "hub")
	for i := range held {
		held[i].Seq = 0 // the writer numbers a note by its own clock
	}
	say(held, err)
	say(db.DropNotes(ctx, "acme", "box", "hub", spec.LetGo{IDs: []string{"n-1"}, At: at, Why: "read"}))
	say(db.HeldNotes(ctx, "acme", "box", "hub"))
	say(db.HoldMessage(ctx, spec.HostMessage{ID: "m-1", Project: "acme", From: "lead", To: "hub", Text: "look", At: at}, "box"))
	say(db.PutNotice(ctx, spec.Notice{Project: "acme", Ask: "a-1", Channel: "ntfy", To: "hub"}))
	say(db.OpenNotices(ctx, "acme"))
}
