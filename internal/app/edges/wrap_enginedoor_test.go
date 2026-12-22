package edges

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubEngineDoor is an EngineDoor that answers what the test sets.
type stubEngineDoor struct{ err error }

func (s stubEngineDoor) Up(context.Context) error               { return s.err }
func (s stubEngineDoor) Await(context.Context, time.Time) error { return s.err }
func (s stubEngineDoor) Fleets(context.Context) (spec.EngineFleets, error) {
	return spec.EngineFleets{Contract: spec.DoorVersion, Fleets: []spec.EngineFleet{{Name: "acme"}}}, s.err
}
func (s stubEngineDoor) Own(_ context.Context, f spec.Fleet) (spec.EngineFleets, error) {
	name, file := f.Name, f.File
	return spec.EngineFleets{Contract: spec.DoorVersion, Fleets: []spec.EngineFleet{{Name: name, File: file}}}, s.err
}
func (s stubEngineDoor) LetGo(context.Context, string) (spec.EngineFleets, error) {
	return spec.EngineFleets{Contract: spec.DoorVersion}, s.err
}
func (s stubEngineDoor) Apply(_ context.Context, c spec.EngineCommand) (spec.EngineQueued, error) {
	return spec.EngineQueued{Contract: spec.DoorVersion, ID: c.Command}, s.err
}
func (s stubEngineDoor) Applied(_ context.Context, id string, _ time.Duration) (spec.EngineApplied, bool, error) {
	return spec.EngineApplied{Contract: spec.DoorVersion, ID: id, Code: 5}, s.err == nil, s.err
}
func (s stubEngineDoor) Pending(_ context.Context, fleet string, _ bool, _ time.Duration) (spec.EngineCommand, bool, error) {
	return spec.EngineCommand{Contract: spec.DoorVersion, Fleet: fleet}, s.err == nil, s.err
}
func (s stubEngineDoor) Done(context.Context, spec.EngineApplied) error { return s.err }
func (s stubEngineDoor) Landed(context.Context, string, []spec.EngineAction) error {
	return s.err
}

// The wrapped socket client returns what the bare one returns for every
// request, and appends one edge event per request, a failed one with its
// reason code, under the request's own op, its target the fleet it names.
//
// What it costs when this fails: a fleet owned or let go that the edges do
// not show, or a result the wrapper changed on the way back.
func TestWrapEngineDoor(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, c := range []struct { //nolint:paralleltest // serial: each WrapEngineDoor registers into the package's links
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{name: "ok", want: spec.OutcomeOK},
		{name: "down", err: spec.ErrEngineDown, want: spec.OutcomeFailed, reason: ReasonError},
	} {
		t.Run(c.name, func(t *testing.T) {
			inner := stubEngineDoor{err: c.err}
			var got []event.Event
			rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
			w, err := WrapEngineDoor(inner, rec, EngineDoorLink())
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if werr, ierr := w.Up(ctx), inner.Up(ctx); !errors.Is(werr, ierr) {
				t.Errorf("up: %v, want %v", werr, ierr)
			}
			if werr, ierr := w.Await(ctx, time.Time{}), inner.Await(ctx, time.Time{}); !errors.Is(werr, ierr) {
				t.Errorf("await: %v, want %v", werr, ierr)
			}
			wo, werr := w.Own(ctx, spec.Fleet{Name: "acme", File: "/box/acme/skein.toml"})
			io, ierr := inner.Own(ctx, spec.Fleet{Name: "acme", File: "/box/acme/skein.toml"})
			wl, werr2 := w.LetGo(ctx, "acme")
			il, ierr2 := inner.LetGo(ctx, "acme")
			if !reflect.DeepEqual(wo, io) || !errors.Is(werr, ierr) || !reflect.DeepEqual(wl, il) || !errors.Is(werr2, ierr2) {
				t.Fatalf("a request returned another result than the client's")
			}
			wf, werr3 := w.Fleets(ctx)
			inf, ierr3 := inner.Fleets(ctx)
			if !reflect.DeepEqual(wf, inf) || !errors.Is(werr3, ierr3) {
				t.Errorf("fleets: %+v %v, want %+v %v", wf, werr3, inf, ierr3)
			}
			ops := []string{"up", "await", "own", "let-go", "fleets"}
			if len(got) != len(ops) {
				t.Fatalf("%d events, want %d", len(got), len(ops))
			}
			for i, op := range ops {
				e := edgeOf(t, got[i])
				target := "acme"
				if op == "up" || op == "await" || op == "fleets" {
					target = ""
				}
				if got[i].Kind != "skein.edge.engineclient."+op || e.Outcome != c.want || e.Reason != c.reason || e.Target != target {
					t.Errorf("%s: event %q %+v", op, got[i].Kind, e)
				}
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0].Adapter != "engineclient" {
		t.Errorf("linked %+v, want engineclient once", l)
	}
}

// stubEngineRows is an EngineRows that answers err to every write.
type stubEngineRows struct{ err error }

func (s stubEngineRows) PutOrchestrator(context.Context, spec.Orchestrator) error { return s.err }
func (s stubEngineRows) PutAgentState(context.Context, spec.AgentState) error     { return s.err }
func (s stubEngineRows) SeeAgent(context.Context, string, string, string, time.Time) error {
	return s.err
}
func (s stubEngineRows) PutQueued(context.Context, spec.Queued) error { return s.err }
func (s stubEngineRows) Queued(context.Context, string) ([]spec.Queued, error) {
	return nil, s.err
}
func (s stubEngineRows) PutTimer(context.Context, spec.Timer) error { return s.err }

// The wrapped rows client returns what the bare one returns for each
// write, and appends one edge event per write, a failed one with its
// reason code, its target the fleet the row names.
//
// What it costs when this fails: an agent's state the worker sent that
// the edges do not show, or a failed send reported as sent.
func TestWrapEngineRows(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, c := range []struct { //nolint:paralleltest // serial: each WrapEngineRows registers into the package's links
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{name: "ok", want: spec.OutcomeOK},
		{name: "down", err: spec.ErrEngineDown, want: spec.OutcomeFailed, reason: ReasonError},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []event.Event
			rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
			w, err := WrapEngineRows(stubEngineRows{err: c.err}, rec, EngineDoorLink())
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err := w.PutOrchestrator(ctx, spec.Orchestrator{Project: "acme"}); !errors.Is(err, c.err) {
				t.Errorf("orchestrator: %v, want %v", err, c.err)
			}
			if err := w.PutAgentState(ctx, spec.AgentState{Project: "acme", Agent: "hub"}); !errors.Is(err, c.err) {
				t.Errorf("agent-state: %v, want %v", err, c.err)
			}
			if err := w.SeeAgent(ctx, "acme", "box", "hub", time.Now()); !errors.Is(err, c.err) {
				t.Errorf("seen: %v, want %v", err, c.err)
			}
			if len(got) != 3 {
				t.Fatalf("%d events, want 3", len(got))
			}
			for i, op := range []string{"orchestrator", "agent-state", "seen"} {
				e := edgeOf(t, got[i])
				if got[i].Kind != "skein.edge.engineclient."+op || e.Outcome != c.want || e.Reason != c.reason || e.Target != "acme" {
					t.Errorf("%s: event %q %+v", op, got[i].Kind, e)
				}
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0].Adapter != "engineclient" {
		t.Errorf("linked %+v, want engineclient once", l)
	}
}

// The Command call, wrapped, returns what the bare client returns on both
// sides, the command's and the worker's, and appends one edge event per
// request, a failed one with its reason code, its target the fleet where
// the request names one.
//
// What it costs when this fails: a Command handed on or applied that the
// edges do not show, or an outcome the wrapper changed on the way back.
func TestWrapTheCommandCall(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, failed := range []error{nil, spec.ErrEngineNoWorker} {
		inner := stubEngineDoor{err: failed}
		var got []event.Event
		rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
		d, err := WrapEngineDoor(inner, rec, EngineDoorLink())
		if err != nil {
			t.Fatal(err)
		}
		w, err := WrapEngineCommands(inner, rec, EngineDoorLink())
		if err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		cmd := spec.EngineCommand{Fleet: "acme", Command: "start"}
		wq, werr := d.Apply(ctx, cmd)
		iq, ierr := inner.Apply(ctx, cmd)
		wa, wdone, werr2 := d.Applied(ctx, "start", time.Second)
		ia, idone, ierr2 := inner.Applied(ctx, "start", time.Second)
		wp, wok, werr3 := w.Pending(ctx, "acme", true, time.Second)
		ip, iok, ierr3 := inner.Pending(ctx, "acme", true, time.Second)
		if !reflect.DeepEqual(wq, iq) || !errors.Is(werr, ierr) || !reflect.DeepEqual(wa, ia) || wdone != idone || !errors.Is(werr2, ierr2) ||
			!reflect.DeepEqual(wp, ip) || wok != iok || !errors.Is(werr3, ierr3) || !errors.Is(w.Done(ctx, wa), inner.Done(ctx, wa)) ||
			!errors.Is(w.Landed(ctx, "start", nil), inner.Landed(ctx, "start", nil)) {
			t.Fatalf("%v: a call returned another result than the client's", failed)
		}
		want, reason := spec.OutcomeOK, ""
		if failed != nil {
			want, reason = spec.OutcomeFailed, ReasonError
		}
		for i, c := range []struct{ op, target string }{{"apply", "acme"}, {"applied", ""}, {"pending", "acme"}, {"done", ""}, {"landed", ""}} {
			if i >= len(got) {
				t.Fatalf("%v: %d events, want 4", failed, len(got))
			}
			e := edgeOf(t, got[i])
			if got[i].Kind != "skein.edge.engineclient."+c.op || e.Outcome != want || e.Reason != reason || e.Target != c.target {
				t.Errorf("%v %s: event %q %+v", failed, c.op, got[i].Kind, e)
			}
		}
	}
}

// stubEngineLedger is an EngineLedger that sends line, then answers err.
type stubEngineLedger struct {
	line string
	err  error
}

func (s stubEngineLedger) Ledger(_ context.Context, _, _ string, w io.Writer) error {
	if _, err := io.WriteString(w, s.line); err != nil {
		return err
	}
	return s.err
}

// The wrapped ledger client sends what the bare one sends and returns what
// it returns, and appends one edge event per read, a failed one with its
// reason code, its target the fleet read.
//
// What it costs when this fails: a fleet's ledger read that the edges do
// not show, or a failed read reported as done.
func TestWrapEngineLedger(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	for _, c := range []struct { //nolint:paralleltest // serial: each WrapEngineLedger registers into the package's links
		name   string
		err    error
		want   spec.Outcome
		reason string
	}{
		{name: "ok", want: spec.OutcomeOK},
		{name: "down", err: spec.ErrEngineDown, want: spec.OutcomeFailed, reason: ReasonError},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got []event.Event
			rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
			w, err := WrapEngineLedger(stubEngineLedger{line: "box 1\n", err: c.err}, rec, EngineDoorLink())
			if err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			if err := w.Ledger(context.Background(), "acme", "", &out); !errors.Is(err, c.err) || out.String() != "box 1\n" {
				t.Errorf("ledger: %q (%v), want the line and %v", out.String(), err, c.err)
			}
			if len(got) != 1 {
				t.Fatalf("%d events, want 1", len(got))
			}
			if e := edgeOf(t, got[0]); got[0].Kind != "skein.edge.engineclient.ledger" || e.Outcome != c.want || e.Reason != c.reason || e.Target != "acme" {
				t.Errorf("ledger: event %q %+v", got[0].Kind, e)
			}
		})
	}
	if l := Linked(); len(l) != 1 || l[0].Adapter != "engineclient" {
		t.Errorf("linked %+v, want engineclient once", l)
	}
}

func (s stubEngineLedger) LedgerAfter(ctx context.Context, project, machine string, _ uint64, w io.Writer) error {
	return s.Ledger(ctx, project, machine, w)
}
