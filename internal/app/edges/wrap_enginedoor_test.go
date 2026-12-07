package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubEngineDoor is an EngineDoor that answers what the test sets.
type stubEngineDoor struct{ err error }

func (s stubEngineDoor) Up(context.Context) error               { return s.err }
func (s stubEngineDoor) Await(context.Context, time.Time) error { return s.err }
func (s stubEngineDoor) Own(_ context.Context, name, file string) (spec.EngineFleets, error) {
	return spec.EngineFleets{Contract: spec.ContractVersion, Fleets: []spec.EngineFleet{{Name: name, File: file}}}, s.err
}
func (s stubEngineDoor) LetGo(context.Context, string) (spec.EngineFleets, error) {
	return spec.EngineFleets{Contract: spec.ContractVersion}, s.err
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
			var got []spool.Event
			rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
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
			wo, werr := w.Own(ctx, "acme", "/box/acme/skein.toml")
			io, ierr := inner.Own(ctx, "acme", "/box/acme/skein.toml")
			wl, werr2 := w.LetGo(ctx, "acme")
			il, ierr2 := inner.LetGo(ctx, "acme")
			if !reflect.DeepEqual(wo, io) || !errors.Is(werr, ierr) || !reflect.DeepEqual(wl, il) || !errors.Is(werr2, ierr2) {
				t.Fatalf("a request returned another result than the client's")
			}
			if len(got) != 4 {
				t.Fatalf("%d events, want 4", len(got))
			}
			for i, op := range []string{"up", "await", "own", "let-go"} {
				e := edgeOf(t, got[i])
				target := "acme"
				if op == "up" || op == "await" {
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
