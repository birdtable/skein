package edges

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fakeRuntime answers every method with what the test set, and errs with
// err when it is set.
type fakeRuntime struct {
	err   error
	info  spec.Info
	cmd   spec.Command
	reads []spec.SessionRead
	calls []string
}

func (f *fakeRuntime) Name() string { return "cli" }
func (f *fakeRuntime) Caps() spec.CapabilitySet {
	return spec.CapabilitySet{spec.CapStatus: true}
}

func (f *fakeRuntime) Detect(context.Context) (spec.Info, error) {
	f.calls = append(f.calls, "detect")
	return f.info, f.err
}

func (f *fakeRuntime) Start(s spec.StartSpec) (spec.Command, error) {
	f.calls = append(f.calls, "start "+s.Agent)
	return f.cmd, f.err
}

func (f *fakeRuntime) Resume(ref spec.SessionRef, s spec.StartSpec) (spec.Command, error) {
	f.calls = append(f.calls, "resume "+ref.ID+" "+s.Agent)
	return f.cmd, f.err
}

func (f *fakeRuntime) StandDown(_ context.Context, ref spec.SessionRef, nonce string) error {
	f.calls = append(f.calls, "standdown "+ref.ID+" "+nonce)
	return f.err
}

func (f *fakeRuntime) Sessions(context.Context) ([]spec.SessionRead, error) {
	f.calls = append(f.calls, "sessions")
	return f.reads, f.err
}

// A wrapped runtime returns what the runtime underneath returns, for
// every method, its error the very one, and the runtime sees the same
// calls; each detect, stand-down and sessions read appends one
// skein.edge.runtime.<name>.<op> event, a failed one with its reason
// code, and a start or a resume, which only builds a command line,
// appends none. The runtime is linked once (7.7 rule 10).
//
// What it costs when this fails: a session list skein could not read is
// in no record, so nothing says why the starts were held (B-106), or the
// wrapper changes what a caller gets back.
func TestWrapRuntime(t *testing.T) {
	freshLinks(t)
	ref := spec.SessionRef{Runtime: "cli", ID: "0b5e6f3c-1a2b-4c3d-8e9f-001122334455"}
	s := spec.StartSpec{Project: "acme", Agent: "builder-2"}
	for _, failing := range []error{nil, context.DeadlineExceeded} {
		fake := func() *fakeRuntime {
			return &fakeRuntime{err: failing, info: spec.Info{Path: "/usr/bin/cli", Version: "1.2.3"},
				cmd:   spec.Command{Argv: []string{"cli", "--session-id", ref.ID}, Dir: "/work"},
				reads: []spec.SessionRead{{Path: "/home/someone/.cli/sessions/1.json", Source: spec.SourceRecord}}}
		}
		inner, bare := fake(), fake()
		var events []event.Event
		r := &Recorder{Now: func() time.Time { return time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC) },
			Append: func(e event.Event) error { events = append(events, e); return nil }}
		rt, err := WrapRuntime(r, inner)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		rows := []struct {
			op       string
			recorded bool
			call     func(spec.Runtime) []any
		}{
			{"detect", true, func(rt spec.Runtime) []any { got, err := rt.Detect(ctx); return []any{got, err} }},
			{"standdown", true, func(rt spec.Runtime) []any { return []any{rt.StandDown(ctx, ref, "n-1")} }},
			{"sessions", true, func(rt spec.Runtime) []any { got, err := rt.Sessions(ctx); return []any{got, err} }},
			{"start", false, func(rt spec.Runtime) []any { got, err := rt.Start(s); return []any{got, err} }},
			{"resume", false, func(rt spec.Runtime) []any { got, err := rt.Resume(ref, s); return []any{got, err} }},
			{"name", false, func(rt spec.Runtime) []any { return []any{rt.Name(), error(nil)} }},
			{"caps", false, func(rt spec.Runtime) []any { return []any{rt.Caps(), error(nil)} }},
		}
		for _, row := range rows {
			before := len(events)
			got, want := row.call(rt), row.call(bare)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s (err %v): the wrapper returned %v, the runtime %v", row.op, failing, got, want)
			}
			if last := got[len(got)-1]; failing != nil && last != nil && last != failing { //nolint:errorlint // the very error
				t.Errorf("%s: the error is %v, not the runtime's own", row.op, last)
			}
			want1 := map[bool]int{true: 1, false: 0}[row.recorded]
			if n := len(events) - before; n != want1 {
				t.Errorf("%s (err %v): %d events appended, want %d", row.op, failing, n, want1)
				continue
			}
			if row.recorded {
				checkRuntimeEdge(t, events[len(events)-1], row.op, failing)
			}
		}
		if !slices.Equal(inner.calls, bare.calls) {
			t.Errorf("the runtime underneath saw %q, the bare one %q", inner.calls, bare.calls)
		}
		if got, ok := rt.(interface{ Unwrap() spec.Runtime }); !ok || got.Unwrap() != spec.Runtime(inner) {
			t.Error("the wrapper does not give back the runtime it wraps")
		}
	}
	if got := Linked(); len(got) != 1 || got[0].Adapter != "runtime/cli" || got[0].Direction != localExecAndFiles {
		t.Errorf("linked: %+v", got)
	}
}

// checkRuntimeEdge holds one event to the runtime call it records: its
// kind, its outcome, and its reason code when the call failed.
func checkRuntimeEdge(t *testing.T, ev event.Event, op string, failing error) {
	t.Helper()
	if want := "skein.edge.runtime.cli." + op; ev.Kind != want {
		t.Errorf("%s: the event's kind is %s, want %s", op, ev.Kind, want)
	}
	b, _ := json.Marshal(ev.Data)
	var e spec.Edge
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatal(err)
	}
	switch {
	case failing == nil && e.Outcome != spec.OutcomeOK:
		t.Errorf("%s: a call that worked is %s", op, e.Outcome)
	case errors.Is(failing, context.DeadlineExceeded) && (e.Outcome != spec.OutcomeFailed || e.Reason != ReasonTimeout):
		t.Errorf("%s: a call that timed out is %s, %q", op, e.Outcome, e.Reason)
	}
}
