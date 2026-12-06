package edges

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fakeLauncher answers every method with what the test set, and errs with
// err when it is set.
type fakeLauncher struct {
	err    error
	handle spec.Handle
	list   []spec.Handle
	hold   spec.Holding
	outs   []spec.Outside
	calls  []string
}

func (f *fakeLauncher) Name() string { return "box" }
func (f *fakeLauncher) Capabilities() spec.LauncherCaps {
	return spec.LauncherCaps{Argv: true, Send: true}
}

func (f *fakeLauncher) Open(h spec.Handle) (spec.Command, bool) {
	f.calls = append(f.calls, "open "+h.Key)
	return spec.Command{Argv: []string{"attach", h.Key}}, h.Key != ""
}

func (f *fakeLauncher) Start(_ context.Context, project, agent string, _ spec.Command) (spec.Handle, error) {
	f.calls = append(f.calls, "start "+project+" "+agent)
	return f.handle, f.err
}

func (f *fakeLauncher) Resume(_ context.Context, h spec.Handle, _ spec.Command) (spec.Handle, error) {
	f.calls = append(f.calls, "resume "+h.Key)
	return f.handle, f.err
}

func (f *fakeLauncher) Close(_ context.Context, h spec.Handle, _ time.Duration) error {
	f.calls = append(f.calls, "close "+h.Key)
	return f.err
}

func (f *fakeLauncher) CloseSettled(_ context.Context, h spec.Handle, _ time.Duration, s spec.Settled) error {
	f.calls = append(f.calls, "close_settled "+h.Key+" "+s.Agent)
	return f.err
}

func (f *fakeLauncher) Outside(_ context.Context, project string) ([]spec.Outside, error) {
	f.calls = append(f.calls, "outside "+project)
	return f.outs, f.err
}

func (f *fakeLauncher) Send(_ context.Context, h spec.Handle, text string) error {
	f.calls = append(f.calls, "send "+h.Key+" "+text)
	return f.err
}

func (f *fakeLauncher) List(_ context.Context, project string) ([]spec.Handle, error) {
	f.calls = append(f.calls, "list "+project)
	return f.list, f.err
}

func (f *fakeLauncher) State(_ context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	f.calls = append(f.calls, "state "+h.Key)
	return f.hold, f.handle, f.err
}

// A wrapped launcher returns what the launcher underneath returns, for
// every method, its error the very one, and the launcher sees the same
// calls; each call appends one skein.edge.launcher.<name>.<op> event, a
// failed one with its reason code, and the launcher is linked once.
//
// What it costs when this fails: a start or a close skein made is in no
// record, so skein edges cannot say what skein did to a session, or the
// wrapper changes what a caller gets back.
func TestWrapLauncher(t *testing.T) {
	freshLinks(t)
	exit := 1
	h := spec.Handle{Launcher: "box", Agent: "builder-2", Key: "acme_builder-2", Version: spec.HandleVersion}
	timeout := context.DeadlineExceeded
	zero := 0
	settled := spec.Settled{Agent: "builder-2", Dirty: &zero, Unpushed: &zero, StoodDown: true}
	for _, failing := range []error{nil, timeout} {
		fake := func() *fakeLauncher {
			return &fakeLauncher{err: failing, handle: h, list: []spec.Handle{h}, hold: spec.Holding{Is: spec.HoldGone, Exit: &exit},
				outs: []spec.Outside{{Launcher: "box", Key: "notes", Name: "notes"}}}
		}
		inner, bare := fake(), fake()
		var events []spool.Event
		r := &Recorder{Now: func() time.Time { return time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC) },
			Append: func(e spool.Event) error { events = append(events, e); return nil }}
		l, err := WrapLauncher(r, inner)
		if err != nil {
			t.Fatal(err)
		}
		ctx, c := context.Background(), spec.Command{Argv: []string{"agent"}}
		rows := []struct {
			op   string
			call func(spec.Launcher) []any
		}{
			{"start", func(l spec.Launcher) []any { got, err := l.Start(ctx, "acme", "builder-2", c); return []any{got, err} }},
			{"resume", func(l spec.Launcher) []any { got, err := l.Resume(ctx, h, c); return []any{got, err} }},
			{"close", func(l spec.Launcher) []any { return []any{l.Close(ctx, h, time.Second)} }},
			{"close_settled", func(l spec.Launcher) []any { return []any{l.CloseSettled(ctx, h, time.Second, settled)} }},
			{"outside", func(l spec.Launcher) []any { got, err := l.Outside(ctx, "acme"); return []any{got, err} }},
			{"send", func(l spec.Launcher) []any { return []any{l.Send(ctx, h, "hello")} }},
			{"list", func(l spec.Launcher) []any { got, err := l.List(ctx, "acme"); return []any{got, err} }},
			{"state", func(l spec.Launcher) []any { a, b, err := l.State(ctx, h); return []any{a, b, err} }},
		}
		for _, row := range rows {
			before := len(events)
			got, want := row.call(l), row.call(bare)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s (err %v): the wrapper returned %v, the launcher %v", row.op, failing, got, want)
			}
			if last := got[len(got)-1]; failing != nil && last != failing { //nolint:errorlint // the very error
				t.Errorf("%s: the error is %v, not the launcher's own", row.op, last)
			}
			if len(events) != before+1 {
				t.Errorf("%s (err %v): %d events appended, want 1", row.op, failing, len(events)-before)
				continue
			}
			checkLauncherEdge(t, events[len(events)-1], row.op, failing)
		}
		before := len(events)
		gotCmd, gotOK := l.Open(h)
		wantCmd, wantOK := bare.Open(h)
		if !reflect.DeepEqual(gotCmd, wantCmd) || gotOK != wantOK {
			t.Errorf("open: the wrapper returned %v, %v, the launcher %v, %v", gotCmd, gotOK, wantCmd, wantOK)
		}
		if n := len(events) - before; n != 0 {
			t.Errorf("open builds a command and calls nothing, but %d events were appended", n)
		}
		if !slices.Equal(inner.calls, bare.calls) {
			t.Errorf("the launcher underneath saw %q, the bare one %q", inner.calls, bare.calls)
		}
		if got, ok := l.(interface{ Unwrap() spec.Launcher }); !ok || got.Unwrap() != spec.Launcher(inner) {
			t.Error("the wrapper does not give back the launcher it wraps")
		}
	}
	if got := Linked(); len(got) != 1 || got[0].Adapter != "launcher/box" || got[0].Direction != "out, local exec" {
		t.Errorf("linked: %+v", got)
	}
}

// checkLauncherEdge holds one event to the launcher call it records: its
// kind, its outcome, and its reason code when the call failed.
func checkLauncherEdge(t *testing.T, ev spool.Event, op string, failing error) {
	t.Helper()
	if want := "skein.edge.launcher.box." + op; ev.Kind != want {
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
	if op == "send" && (e.BytesOut == nil || *e.BytesOut != int64(len("hello"))) {
		t.Errorf("send: bytes out %v, want the text's length", e.BytesOut)
	}
}

// roledLauncher is fakeLauncher with the two roles the wrapper records.
type roledLauncher struct {
	fakeLauncher
	all  []spec.Labelled
	dead int
}

func (r *roledLauncher) ListAll(context.Context) ([]spec.Labelled, error) { return r.all, r.err }

func (r *roledLauncher) CloseDead(context.Context, spec.Handle) error { r.dead++; return r.err }

// A wrapped launcher records its list of every
// project's sessions (the machine cap's) and its close of a dead pane
// as skein.edge.launcher.<name>.list_all and .close_dead, and returns
// what the launcher returns. Asked of a launcher without the role, each is
// the answer its callers give for that: ListAll the words mux.go and the
// machine cap print, CloseDead spec.ErrNotSupported, both recorded as
// failed, not_supported, and nothing is called.
//
// What it costs when this fails: every start's count of the machine's
// sessions reaches tmux with no edge event, so an outside call the
// acceptance comparison (edges_test.go) holds is in no record.
func TestAWrappedLauncherRecordsItsListAllAndDeadCloses(t *testing.T) {
	freshLinks(t)
	ctx := context.Background()
	h := spec.Handle{Launcher: "box", Agent: "builder-2", Key: "acme_builder-2"}
	var events []spool.Event
	r := &Recorder{Now: func() time.Time { return time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC) },
		Append: func(e spool.Event) error { events = append(events, e); return nil }}
	with := &roledLauncher{all: []spec.Labelled{{Project: "acme", Handle: h}}}
	w, err := WrapLauncher(r, with)
	if err != nil {
		t.Fatal(err)
	}
	all, err := w.(spec.AllLister).ListAll(ctx)
	if err != nil || !reflect.DeepEqual(all, with.all) || len(events) != 1 {
		t.Fatalf("ListAll through the wrapper: %v, %v, %d events", all, err, len(events))
	}
	checkLauncherEdge(t, events[0], "list_all", nil)
	if err := w.(spec.DeadCloser).CloseDead(ctx, h); err != nil || with.dead != 1 || len(events) != 2 {
		t.Fatalf("CloseDead through the wrapper: %v, %d closes, %d events", err, with.dead, len(events))
	}
	checkLauncherEdge(t, events[1], "close_dead", nil)

	without, err := WrapLauncher(r, &fakeLauncher{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = without.(spec.AllLister).ListAll(ctx)
	if !errors.Is(err, spec.ErrNotSupported) || err.Error() != "the box launcher cannot list other projects' sessions" {
		t.Errorf("ListAll of a launcher that cannot: %v", err)
	}
	if err := without.(spec.DeadCloser).CloseDead(ctx, h); !errors.Is(err, spec.ErrNotSupported) {
		t.Errorf("CloseDead of a launcher that cannot: %v", err)
	}
	for i, op := range []string{"list_all", "close_dead"} {
		b, _ := json.Marshal(events[2+i].Data)
		var e spec.Edge
		if err := json.Unmarshal(b, &e); err != nil {
			t.Fatal(err)
		}
		if events[2+i].Kind != "skein.edge.launcher.box."+op || e.Outcome != spec.OutcomeFailed || e.Reason != ReasonNotSupported {
			t.Errorf("%s of a launcher that cannot: %s, %s, %q", op, events[2+i].Kind, e.Outcome, e.Reason)
		}
	}
}
