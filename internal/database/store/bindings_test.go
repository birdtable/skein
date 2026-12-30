//go:build cgo

package store

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet keeps which session each agent is: a binding read back whole, its
// pid unread where its start said none, a later put in place of the earlier,
// an agent with none ErrNoBinding, a binding missing what it names refused,
// and a move that gives the row to the new name and refuses a name that has
// one.
//
// What it costs when this fails: status reads an agent as another session,
// or as not started, and a stop or a resume acts on the wrong conversation.
func TestAFleetKeepsWhichSessionEachAgentIs(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	pid := 4242
	full := spec.Binding{Schema: 2, Project: "acme", Agent: "builder-2", SessionID: "s-1", Transcript: "/t/s-1.jsonl", Cwd: "/w",
		PID: &pid, PIDStart: "Mon 9 Dec", Source: "startup", Config: "3f2a9c1d0e4b", Home: "work", Account: "a@example.com",
		AccountBy: spec.AccountByRoster, RunID: "run-1", At: at, Step: 3, InTurn: true}
	if err := w.PutBinding(ctx, full); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Binding(ctx, "acme", "builder-2"); err != nil || !reflect.DeepEqual(got, full) {
		t.Errorf("builder-2's binding reads %+v %v, want %+v", got, err, full)
	}
	bare := spec.Binding{Schema: 2, Project: "acme", Agent: "builder-2", SessionID: "s-2", At: at.Add(time.Minute)}
	if err := w.PutBinding(ctx, bare); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Binding(ctx, "acme", "builder-2"); err != nil || !reflect.DeepEqual(got, bare) || got.PID != nil {
		t.Errorf("the later binding reads %+v %v, want %+v with its pid unread", got, err, bare)
	}
	if _, err := w.Binding(ctx, "acme", "hub"); !errors.Is(err, spec.ErrNoBinding) {
		t.Errorf("hub, never bound: %v, want ErrNoBinding", err)
	}
	if err := w.PutBinding(ctx, spec.Binding{Project: "acme", Agent: "hub", At: at}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a binding with no session: %v, want refused", err)
	}

	if err := w.MoveBinding(ctx, "acme", "builder-2", "builder-3"); err != nil {
		t.Fatal(err)
	}
	moved := bare
	moved.Agent = "builder-3"
	if got, err := w.Binding(ctx, "acme", "builder-3"); err != nil || !reflect.DeepEqual(got, moved) {
		t.Errorf("the moved binding reads %+v %v, want %+v", got, err, moved)
	}
	if _, err := w.Binding(ctx, "acme", "builder-2"); !errors.Is(err, spec.ErrNoBinding) {
		t.Errorf("the old name still has a binding: %v", err)
	}
	if err := w.MoveBinding(ctx, "acme", "nobody", "builder-9"); err != nil {
		t.Errorf("moving a name with no binding: %v, want nothing to do", err)
	}
	if err := w.PutBinding(ctx, spec.Binding{Project: "acme", Agent: "hub", SessionID: "h-1", At: at}); err != nil {
		t.Fatal(err)
	}
	if err := w.MoveBinding(ctx, "acme", "builder-3", "hub"); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a move onto a bound name: %v, want refused", err)
	}
	if got, err := w.Binding(ctx, "acme", "builder-3"); err != nil || got.SessionID != "s-2" {
		t.Errorf("a refused move moved %+v %v", got, err)
	}
}

// A session's start, as the writer takes its event in, keeps its agent's
// binding as the program's StartBinder says, in the event's transaction:
// the start's row carries the binding's run, a start the binder keeps the
// old binding against says so in its row, and the same event taken in again
// changes no binding. An event the hook's own process sent with no run,
// config or step is stamped from the binding where that is its session, and
// one of another session is left as it came.
//
// What it costs when this fails: a start replayed from the unsent file
// binds the agent back to an old session, or a watched file's event reads
// as no run's and no step's.
func TestAStartIsBoundAsItIsTakenIn(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	w.BindStarts(func(e spec.SpoolEvent, old spec.Binding, err error) (spec.Binding, bool, string) {
		if err == nil && old.SessionID != e.Session && e.TS.Before(old.At) {
			return spec.Binding{}, false, "kept: session " + old.SessionID + " was bound after this start"
		}
		return spec.Binding{Project: e.Project, Agent: e.Agent, SessionID: e.Session, RunID: "run-of-" + e.Session, Config: e.ConfigVer, At: e.TS}, true, ""
	})
	ev := func(id, session, kind string, ts time.Time) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: ts, Project: "acme", Agent: "hub", Session: session, Kind: kind, Src: "hook"}
	}
	put := func(e spec.SpoolEvent) {
		t.Helper()
		if err := w.PutEvent(ctx, e, nil); err != nil {
			t.Fatal(err)
		}
	}
	row := func(id string) (run, step, config, fields string) {
		t.Helper()
		var r, s, c, f sql.NullString
		if err := w.s.db.QueryRowContext(ctx, `SELECT run_id, step_id, config_version_id, CAST(fields AS VARCHAR) FROM events WHERE id = ?`, id).Scan(&r, &s, &c, &f); err != nil {
			t.Fatal(err)
		}
		return r.String, s.String, c.String, f.String
	}

	startB := ev("e-b", "s-b", spec.SpoolSessionStart, at)
	startB.ConfigVer = "c0ffee"
	put(startB)
	if b, err := w.Binding(ctx, "acme", "hub"); err != nil || b.SessionID != "s-b" || b.RunID != "run-of-s-b" {
		t.Fatalf("the start bound %+v %v, want s-b in run-of-s-b", b, err)
	}
	if run, _, _, _ := row("e-b"); run != "run-of-s-b" {
		t.Errorf("the start's row is of run %q, want its binding's", run)
	}
	put(ev("e-a", "s-a", spec.SpoolSessionStart, at.Add(-time.Minute)))
	if b, err := w.Binding(ctx, "acme", "hub"); err != nil || b.SessionID != "s-b" {
		t.Errorf("a late start of s-a bound %+v %v, want s-b kept", b, err)
	}
	if _, _, _, fields := row("e-a"); !strings.Contains(fields, "kept: session s-b was bound after this start") {
		t.Errorf("the late start's row does not say s-b was kept: %s", fields)
	}

	turned := spec.Binding{Project: "acme", Agent: "hub", SessionID: "s-b", RunID: "run-of-s-b", Config: "c0ffee", At: at, Step: 5, InTurn: true}
	if err := w.PutBinding(ctx, turned); err != nil {
		t.Fatal(err)
	}
	put(startB)
	if b, err := w.Binding(ctx, "acme", "hub"); err != nil || b.Step != 5 {
		t.Errorf("the start taken in again bound %+v %v, want the binding left at step 5", b, err)
	}
	put(ev("e-wake", "s-b", spec.SpoolNative, at.Add(time.Minute)))
	if run, step, config, _ := row("e-wake"); run != "run-of-s-b" || step != "s-b:5" || config != "c0ffee" {
		t.Errorf("the hook's own event is stamped run %q step %q config %q, want its binding's", run, step, config)
	}
	turned.Step = 9
	if err := w.PutBinding(ctx, turned); err != nil {
		t.Fatal(err)
	}
	put(ev("e-wake", "s-b", spec.SpoolNative, at.Add(time.Minute)))
	if _, step, _, _ := row("e-wake"); step != "s-b:5" {
		t.Errorf("the hook's event taken in again is of step %q, want its first row's s-b:5 kept", step)
	}
	put(ev("e-other", "s-x", spec.SpoolNative, at.Add(time.Minute)))
	if run, step, config, _ := row("e-other"); run != "" || step != "" || config != "" {
		t.Errorf("another session's event is stamped run %q step %q config %q, want none", run, step, config)
	}
}

// A fleet lists its bindings and its instances in one read each, by agent
// and by name, and no other fleet's.
//
// What it costs when this fails: a fleet's read asks the Engine once an
// agent again, or lists another fleet's agent as its own.
func TestAFleetListsItsBindingsAndInstancesInOneRead(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	for _, b := range []spec.Binding{
		{Project: "acme", Agent: "hub", SessionID: "s-1", At: at},
		{Project: "acme", Agent: "builder", SessionID: "s-2", At: at},
		{Project: "other", Agent: "hub", SessionID: "s-3", At: at},
	} {
		if err := w.PutBinding(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	for _, in := range []spec.Instance{{Project: "acme", Name: "builder-x1", Kind: "builder", At: at}, {Project: "other", Name: "builder-y1", Kind: "builder", At: at}} {
		if err := w.PutInstance(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.Bindings(ctx, "acme")
	if err != nil || len(got) != 2 || got[0].Agent != "builder" || got[1].SessionID != "s-1" {
		t.Errorf("bindings: %+v, %v, want builder and hub of acme", got, err)
	}
	ins, err := w.Instances(ctx, "acme")
	if err != nil || len(ins) != 1 || ins[0].Name != "builder-x1" {
		t.Errorf("instances: %+v, %v, want builder-x1 of acme", ins, err)
	}
}

// A fleet's list of bindings is one query whatever the fleet's size: the
// calls into C it makes for forty agents are far fewer than four times
// those for ten, where a query an agent made them grow with each binding.
//
// What it costs when this fails: every read of a fleet, a worker's round
// and each send and up, asks the database once an agent, about 270 calls
// into C a binding, twice the Engine's calls for a send at 40 agents.
func TestAFleetListsItsBindingsInOneQueryWhateverItsSize(t *testing.T) { //nolint:paralleltest // serial: it counts the process's calls into C, which another test's would add to
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	calls := func(agents int) int64 {
		for i := range agents {
			if err := w.PutBinding(ctx, spec.Binding{Project: "acme", Agent: fmt.Sprintf("a%02d", i), SessionID: fmt.Sprintf("s-%d", i), Cwd: "/work", Source: "startup", At: at}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.Bindings(ctx, "acme"); err != nil { // warm: the statement prepared
			t.Fatal(err)
		}
		before := runtime.NumCgoCall()
		got, err := w.Bindings(ctx, "acme")
		n := runtime.NumCgoCall() - before
		if err != nil || len(got) != agents {
			t.Fatalf("%d agents: %d bindings listed, %v", agents, len(got), err)
		}
		return n
	}
	few, many := calls(10), calls(40)
	t.Logf("calls into C: %d for 10 bindings, %d for 40", few, many)
	if many > 2*few {
		t.Errorf("listing 40 bindings made %d calls into C and 10 made %d: more than twice, so the list asks once an agent", many, few)
	}
}
