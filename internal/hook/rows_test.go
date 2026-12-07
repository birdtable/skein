package hook

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each line recorded in answering a question is put as a row too, the same
// event, under the ids the hook's own fallback would write; a row that can't
// be written leaves the line and the answer as they were.
//
// What it costs when this fails: the database lacks what the spool holds, or
// holds it twice once the hook records it again.
func TestAnAnswersLinesAreRowsToo(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for name, refused := range map[string]error{"kept": nil, "refused": errors.New("no database")} {
		x := newFixture(t, "builder-2", "paused")
		var rows []spec.SpoolEvent
		put := func(ctx context.Context, e spec.SpoolEvent, _ []byte) error {
			rows = append(rows, e)
			return errors.Join(ctx.Err(), refused)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ask := spec.HookAsk{Contract: spec.ContractVersion, ID: "q1", Runtime: Runtime, Event: EvPreToolUse, Guard: GuardGate,
			Payload: []byte(bash("git push origin HEAD")),
			Caller:  spec.HookCaller{Project: "acme", Agent: "builder-2", Config: x.d.Env.Config, LaunchContract: x.d.Env.Contract}}
		a, err := Answer(ctx, ask, x.d.RecordsInto(ctx, put), nil)
		if err != nil || a.Decision != spec.HookRefuse {
			t.Fatalf("%s: answered %v %v, want the gate's refusal", name, a.Decision, err)
		}
		if len(rows) == 0 || !reflect.DeepEqual(rows, x.events) {
			t.Errorf("%s: the rows are %+v and the lines %+v, want the same events", name, rows, x.events)
		}
		for _, e := range rows {
			if e.ID != "q1."+e.Kind+".1" || e.TS.IsZero() || e.Machine == "" || e.Project != "acme" {
				t.Errorf("%s: a row %+v, want the question's id for it and a time, a machine and the project", name, e)
			}
		}
	}
}

// takesEvents is an engine that leaves every question to the hook and takes
// events, each send ending as err says.
type takesEvents struct {
	err  error
	rows []spec.SpoolEvent
	ids  []string
}

func (e *takesEvents) AskHook(_ context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	e.ids = append(e.ids, ask.ID)
	return spec.HookAnswer{}, spec.ErrEngineNotAsked
}

func (e *takesEvents) PutEvent(_ context.Context, ev spec.SpoolEvent, _ []byte) error {
	e.rows = append(e.rows, ev)
	return e.err
}

// A hook left its own question records as it did, and sends each line to the
// engine as a row under the question's ids; once a send fails it sends no
// more, and a row the engine refuses does not end them.
//
// What it costs when this fails: the database lacks the hook's events, holds
// one twice, or every line waits on an engine that does not answer.
func TestAHooksOwnLinesAreSentAsRows(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for _, c := range []struct {
		name string
		err  error
		all  bool
	}{
		{"taken", nil, true},
		{"refused row", spec.ErrRefusedRow, true},
		{"down", spec.ErrEngineDown, false},
	} {
		x := newFixture(t, "builder-2", "paused")
		e := &takesEvents{err: c.err}
		d := x.d
		d.Engine = e
		d.In = strings.NewReader(bash("git push origin HEAD"))
		Run(Runtime, EvPreToolUse, GuardGate, d)
		denied(t, x)
		if len(x.events) != 1 || len(e.rows) != 1 || len(e.ids) != 1 || !reflect.DeepEqual(e.rows[0], x.events[0]) ||
			e.rows[0].ID != e.ids[0]+"."+e.rows[0].Kind+".1" {
			t.Fatalf("%s: asked %q, sent %+v of the lines %+v, want the one line under the question's id", c.name, e.ids, e.rows, x.events)
		}
		sends := d.sendsRows()
		for range 3 {
			if err := sends.Record(sends.Dirs, spec.SpoolEvent{Project: "acme", Kind: "stop", Src: "hook"}); err != nil && c.err == nil {
				t.Fatalf("%s: record: %v", c.name, err)
			}
		}
		want := 4 // the run's one line and these three
		if !c.all {
			want = 2
		}
		if len(x.events) != 4 || len(e.rows) != want {
			t.Errorf("%s: %d rows sent of %d lines, want %d of 4", c.name, len(e.rows), len(x.events), want)
		}
	}
}

// A session's start sends no row; the entry beside it sends one, the same
// event as the start's line, and writes no second line.
//
// What it costs when this fails: a resumed session's last row is its old end,
// the start waits on the engine, or the spool holds two starts.
func TestTheEntryBesideAStartSendsItsRow(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "paused")
	e := &takesEvents{}
	d := x.d
	d.Engine, d.Bind, d.Bound = e, bound.Write, bound.Read // the start's line takes its stamps from the binding
	const start = `{"hook_event_name":"SessionStart","session_id":"s-1","source":"resume","model":"m","transcript_path":"/t"}`
	d.In = strings.NewReader(start)
	Run(Runtime, EvSessionStart, "", d)
	if len(e.rows) != 0 || len(x.events) != 1 {
		t.Fatalf("the start sent %+v and wrote %+v, want no row and its one line", e.rows, x.events)
	}
	d.In = strings.NewReader(start)
	Run(Runtime, EvSessionStart, WakeAtBind, d)
	if len(e.rows) != 1 || len(x.events) != 1 {
		t.Fatalf("the entry beside it sent %+v, the lines %+v, want one row and no second line", e.rows, x.events)
	}
	line, err := spool.Held(x.events[0])
	if err != nil {
		t.Fatal(err)
	}
	row := e.rows[0]
	if row.ID == "" || row.TS.IsZero() {
		t.Errorf("a row with no id or time: %+v", row)
	}
	row.ID, row.TS = line.ID, line.TS
	if !reflect.DeepEqual(row, line) {
		t.Errorf("the row is %+v and the line %+v, want the same event", row, line)
	}
}
