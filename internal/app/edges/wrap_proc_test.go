package edges

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fakeProcs answers every method with what the test set, and errs with
// err when it is set; Alive answers alive.
type fakeProcs struct {
	err   error
	table spec.ProcTable
	alive spec.Tri
	calls []string
}

func (f *fakeProcs) ReadTable() (spec.ProcTable, error) {
	f.calls = append(f.calls, "table")
	return f.table, f.err
}

func (f *fakeProcs) Alive(pid int, start string) spec.Tri {
	f.calls = append(f.calls, "alive "+strconv.Itoa(pid)+" "+start)
	return f.alive
}

func (f *fakeProcs) Tree(root int) ([]spec.Proc, error) {
	f.calls = append(f.calls, "tree "+strconv.Itoa(root))
	return f.table.Tree(root), f.err
}

// A wrapped process table returns what the table underneath returns, for
// every method, its error the very one, and the table sees the same
// calls; each table read, liveness check and tree read appends one
// skein.edge.proc.<op> event, a failed one with its reason code, a
// liveness the table could not answer failed with the reason unread. The
// table is linked once.
//
// What it costs when this fails: an agent shown unknown because ps could
// not be read is in no record, or the wrapper changes what a caller gets
// back, a liveness of Unread read as No among it.
func TestWrapProc(t *testing.T) {
	freshLinks(t)
	table := spec.ProcTable{
		1:   {PID: 1, PPID: 0, Name: "init", Start: "Mon Nov  3 00:00:00 2026"},
		100: {PID: 100, PPID: 1, Name: "agent", Start: "Mon Nov  3 00:01:00 2026", RSS: 4096},
		101: {PID: 101, PPID: 100, Name: "sh", Start: "Mon Nov  3 00:02:00 2026"},
	}
	cases := []struct {
		name  string
		err   error
		alive spec.Tri
	}{
		{"read", nil, spec.Yes},
		{"gone", nil, spec.No},
		{"unreadable", context.DeadlineExceeded, spec.Unread},
	}
	for _, tc := range cases {
		inner := &fakeProcs{err: tc.err, table: table, alive: tc.alive}
		bare := &fakeProcs{err: tc.err, table: table, alive: tc.alive}
		var events []event.Event
		r := &Recorder{Now: func() time.Time { return time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC) },
			Append: func(e event.Event) error { events = append(events, e); return nil }}
		p, err := WrapProc(r, inner)
		if err != nil {
			t.Fatal(err)
		}
		rows := []struct {
			op, target string
			reason     string // the reason a failed call ends with, "" for ok
			call       func(spec.Processes) []any
		}{
			{"table", "", map[bool]string{true: ReasonTimeout}[tc.err != nil],
				func(p spec.Processes) []any { got, err := p.ReadTable(); return []any{got, err} }},
			{"alive", "100", map[bool]string{true: ReasonUnread}[tc.alive == spec.Unread],
				func(p spec.Processes) []any { return []any{p.Alive(100, "Mon Nov  3 00:01:00 2026")} }},
			{"tree", "100", map[bool]string{true: ReasonTimeout}[tc.err != nil],
				func(p spec.Processes) []any { got, err := p.Tree(100); return []any{got, err} }},
		}
		for _, row := range rows {
			before := len(events)
			got, want := row.call(p), row.call(bare)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s, %s: the wrapper returned %v, the table %v", tc.name, row.op, got, want)
			}
			if n := len(events) - before; n != 1 {
				t.Errorf("%s, %s: %d events appended, want 1", tc.name, row.op, n)
				continue
			}
			checkProcEdge(t, tc.name, events[len(events)-1], row.op, row.target, row.reason)
		}
		if !slices.Equal(inner.calls, bare.calls) {
			t.Errorf("%s: the table underneath saw %q, the bare one %q", tc.name, inner.calls, bare.calls)
		}
		if got, ok := p.(interface{ Unwrap() spec.Processes }); !ok || got.Unwrap() != spec.Processes(inner) {
			t.Errorf("%s: the wrapper does not give back the table it wraps", tc.name)
		}
	}
	if got := Linked(); len(got) != 1 || got[0].Adapter != "proc" || got[0].Direction != localExecAndFiles {
		t.Errorf("linked: %+v", got)
	}
}

// checkProcEdge holds one event to the table read it records: its kind,
// its target, its outcome, and its reason code when the read failed.
func checkProcEdge(t *testing.T, name string, ev event.Event, op, target, reason string) {
	t.Helper()
	if want := "skein.edge.proc." + op; ev.Kind != want {
		t.Errorf("%s, %s: the event's kind is %s, want %s", name, op, ev.Kind, want)
	}
	b, _ := json.Marshal(ev.Data)
	var e spec.Edge
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatal(err)
	}
	if e.Target != target {
		t.Errorf("%s, %s: the target is %q, want %q", name, op, e.Target, target)
	}
	switch {
	case reason == "" && e.Outcome != spec.OutcomeOK:
		t.Errorf("%s, %s: a read that worked is %s, %q", name, op, e.Outcome, e.Reason)
	case reason != "" && (e.Outcome != spec.OutcomeFailed || e.Reason != reason):
		t.Errorf("%s, %s: a read that failed is %s, %q, want failed, %q", name, op, e.Outcome, e.Reason, reason)
	}
}

// argsProcs is a process table that reads command lines too.
type argsProcs struct {
	fakeProcs
	lines []spec.ProcArgs
}

func (a *argsProcs) Args(_ context.Context, program string) ([]spec.ProcArgs, error) {
	a.calls = append(a.calls, "args "+program)
	return a.lines, a.err
}

// The wrapper reads a program's command lines through the
// table underneath, returns what it returned, and records one
// skein.edge.proc.args event whose target is the program, never a line; a
// table that reads no command lines is an error, never none.
//
// What it costs when this fails: the launch check reads no command lines
// through the wired table, so every start is refused, or reads none and a
// hand-run resume goes unseen.
func TestWrapProcReadsCommandLines(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	var events []event.Event
	r := &Recorder{Now: func() time.Time { return time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC) },
		Append: func(e event.Event) error { events = append(events, e); return nil }}
	inner := &argsProcs{lines: []spec.ProcArgs{{PID: 41, Argv: []string{"claude", "--resume", "secret-ish"}}}}
	p, err := WrapProc(r, inner)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := p.(spec.ArgsReader)
	if !ok {
		t.Fatal("the wrapper reads no command lines")
	}
	got, err := a.Args(context.Background(), "claude")
	if err != nil || !reflect.DeepEqual(got, inner.lines) || !slices.Equal(inner.calls, []string{"args claude"}) {
		t.Errorf("%+v, %v, calls %v", got, err, inner.calls)
	}
	if len(events) != 1 {
		t.Fatalf("%d events", len(events))
	}
	checkProcEdge(t, "args", events[0], "args", "claude", "")
	if b, _ := json.Marshal(events[0]); strings.Contains(string(b), "secret-ish") {
		t.Errorf("the event holds a command line: %s", b)
	}
	plain, err := WrapProc(r, &fakeProcs{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.(spec.ArgsReader).Args(context.Background(), "claude"); err == nil {
		t.Error("a table that reads no command lines answered none")
	}
}
