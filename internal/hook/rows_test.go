package hook

import (
	"context"
	"errors"
	"reflect"
	"testing"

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

// takesEvents is an engine that answers no question and takes events, each
// send ending as err says.
type takesEvents struct {
	err  error
	rows []spec.SpoolEvent
}

func (e *takesEvents) AskHook(context.Context, spec.HookAsk) (spec.HookAnswer, error) {
	return spec.HookAnswer{}, spec.ErrEngineNotAsked
}

func (e *takesEvents) PutEvent(_ context.Context, ev spec.SpoolEvent, _ []byte) error {
	e.rows = append(e.rows, ev)
	return e.err
}

// What a hook records in its own process it sends to the engine as rows too;
// once a send fails it sends no more, and a row the engine refuses does not
// end them.
//
// What it costs when this fails: the database lacks the hook's events, or
// every line waits on an engine that does not answer.
func TestAHooksOwnLinesAreSentAsRows(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for _, c := range []struct {
		name string
		err  error
		want int
	}{
		{"taken", nil, 3},
		{"refused row", spec.ErrRefusedRow, 3},
		{"down", spec.ErrEngineDown, 1},
	} {
		x := newFixture(t, "builder-2", "paused")
		e := &takesEvents{err: c.err}
		d := x.d
		d.Engine = e
		sends := d.sendsRows()
		for range 3 {
			if err := sends.Record(sends.Dirs, spec.SpoolEvent{Project: "acme", Kind: "stop", Src: "hook"}); err != nil && c.err == nil {
				t.Fatalf("%s: record: %v", c.name, err)
			}
		}
		if len(x.events) != 3 || len(e.rows) != c.want || !reflect.DeepEqual(e.rows[0], x.events[0]) {
			t.Errorf("%s: %d rows sent of %d lines, want %d of 3", c.name, len(e.rows), len(x.events), c.want)
		}
	}
}
