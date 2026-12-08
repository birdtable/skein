package hook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each event recorded in answering a question is put as a row, under the
// question's ids; only a row that can't be written is kept unsent, the same
// event, and the answer stands either way.
//
// What it costs when this fails: the database lacks an event, or an unsent
// file holds back a session whose rows were written.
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
		want := rows
		if refused == nil {
			want = nil
		}
		if len(rows) == 0 || !reflect.DeepEqual(x.events, want) {
			t.Errorf("%s: the rows are %+v and the kept %+v, want %+v kept", name, rows, x.events, want)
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

// What a hook records in its own process it sends to the engine as rows, and
// keeps unsent only the ones not written; once a send fails it sends no more,
// and a row the engine refuses does not end them.
//
// What it costs when this fails: the database lacks the hook's events, a
// written row is kept unsent too, or every event waits on an engine that
// does not answer.
func TestAHooksOwnLinesAreSentAsRows(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for _, c := range []struct {
		name       string
		err        error
		want, kept int
	}{
		{"taken", nil, 3, 0},
		{"refused row", spec.ErrRefusedRow, 3, 3},
		{"down", spec.ErrEngineDown, 1, 3},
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
		if len(e.rows) != c.want || len(x.events) != c.kept || c.kept > 0 && !reflect.DeepEqual(e.rows[0], x.events[0]) {
			t.Errorf("%s: %d rows sent and %d kept, want %d and %d", c.name, len(e.rows), len(x.events), c.want, c.kept)
		}
	}
}

// A session's start sends no row and keeps one event for the engine, however
// many of its entries run.
//
// What it costs when this fails: a resumed session's last row is its old end,
// the start waits on the engine, or the database holds two starts.
func TestAStartIsKeptOnceForTheEngine(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "paused")
	e := &takesEvents{}
	d := x.d
	d.Engine, d.Bind, d.Bound, d.Record = e, bound.Write, bound.Read, hooks.KeepUnsent
	const start = `{"hook_event_name":"SessionStart","session_id":"s-1","source":"resume","model":"m","transcript_path":"/t"}`
	for _, guard := range []string{"", WakeAtBind} {
		d.In = strings.NewReader(start)
		Run(Runtime, EvSessionStart, guard, d)
	}
	var kept []spec.SpoolEvent
	if err := unsent.TakeIn(d.Dirs.State, func(ev spec.SpoolEvent, _ []byte) error { kept = append(kept, ev); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(e.rows) != 0 || len(kept) != 1 || kept[0].Kind != spec.SpoolSessionStart || kept[0].Session != "s-1" {
		t.Errorf("sent %+v and kept %+v, want no send and the start kept once", e.rows, kept)
	}
}

// A row dropped by any route leaves its session's unsent file: a send that
// fails, one skipped with the allowance spent, and the engine's own write.
// A row that is written leaves none, nor does one while it is sent.
//
// What it costs when this fails: the rows say a working agent is idle, and a
// park closes it mid turn.
func TestADroppedRowLeavesItsSessionMarked(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	marked := func(d Deps) bool {
		t.Helper()
		m, err := unsent.Sessions(d.Dirs.State, "acme")
		if err != nil {
			t.Fatal(err)
		}
		return m["s-1"]
	}
	turn := spec.SpoolEvent{Project: "acme", Session: "s-1", Kind: "turn.start", Src: "hook"}
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{{"written", nil, false}, {"fails", spec.ErrEngineDown, true}, {"refused", spec.ErrRefusedRow, true}} {
		x := newFixture(t, "builder-2", "paused")
		d := x.d
		d.Engine, d.Record = &takesEvents{err: c.err}, hooks.KeepUnsent
		sends := d.sendsRows()
		_ = sends.Record(sends.Dirs, turn)
		if marked(d) != c.want {
			t.Errorf("a send that %s: marked %v", c.name, !c.want)
		}
	}

	// skipped: the first send fails and ends the run's sends
	x := newFixture(t, "builder-2", "paused")
	e := &takesEvents{err: spec.ErrEngineDown}
	d := x.d
	d.Engine, d.Record = e, hooks.KeepUnsent
	sends := d.sendsRows()
	other := turn
	other.Session = "s-0"
	_ = sends.Record(sends.Dirs, other)
	if err := sends.Record(sends.Dirs, turn); err != nil || len(e.rows) != 1 || !marked(d) {
		t.Errorf("a skipped send: %v, %d sent, marked %v", err, len(e.rows), marked(d))
	}

	// in flight: the file is written only once the send has failed
	x = newFixture(t, "builder-2", "paused")
	x.d.Record = hooks.KeepUnsent
	during := false
	into := x.d.RecordsInto(t.Context(), func(context.Context, spec.SpoolEvent, []byte) error {
		during = marked(x.d)
		return nil
	})
	if err := into.Record(into.Dirs, turn); err != nil || during || marked(x.d) {
		t.Errorf("a send in flight: %v, marked during %v, after %v", err, during, marked(x.d))
	}

	// the engine's own write, in answering a question
	into = x.d.RecordsInto(t.Context(), func(context.Context, spec.SpoolEvent, []byte) error { return errors.New("no database") })
	if err := into.Record(into.Dirs, turn); err == nil || !marked(x.d) {
		t.Errorf("the engine's failed write: %v, marked %v", err, marked(x.d))
	}
}

// An event whose data is too large for a row is put with its data as
// content, in the same put, and kept unsent whole when the put fails; the
// engine's take-in gives it as content again.
//
// What it costs when this fails: a large event's data is lost, cut, or names
// content no row was given.
func TestALargeEventIsPutWithItsContent(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	big := strings.Repeat("x", unsent.MaxFields+1)
	for _, fails := range []bool{false, true} {
		x := newFixture(t, "builder-2", "paused")
		x.d.Record = hooks.KeepUnsent
		var row spec.SpoolEvent
		var content []byte
		into := x.d.RecordsInto(t.Context(), func(_ context.Context, e spec.SpoolEvent, payload []byte) error {
			row, content = e, payload
			if fails {
				return spec.ErrEngineDown
			}
			return nil
		})
		e := spec.SpoolEvent{Project: "acme", Session: "s-1", Kind: "tool.post", Src: "hook", Data: map[string]any{"out": big}}
		if err := into.Record(into.Dirs, e); (err != nil) != fails {
			t.Fatalf("fails %v: %v", fails, err)
		}
		if row.Data != nil || row.DataBytes != len(content) || row.DataBlob != digest(content) || !strings.Contains(string(content), big) {
			t.Errorf("fails %v: put %+v with %d bytes, want the data as its content", fails, row, len(content))
		}
		var kept []spec.SpoolEvent
		var given [][]byte
		if err := unsent.TakeIn(x.d.Dirs.State, func(ev spec.SpoolEvent, payload []byte) error {
			kept, given = append(kept, ev), append(given, payload)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if !fails && len(kept) != 0 {
			t.Errorf("a written row kept %+v", kept)
		}
		if fails && (len(kept) != 1 || kept[0].ID != row.ID || kept[0].DataBlob != row.DataBlob || !bytes.Equal(given[0], content)) {
			t.Errorf("a failed put kept %+v, want the row %+v and its content again", kept, row)
		}
	}
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
