package hooks

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Record hands the caller the write's error and lays a line only for a
// session skein started; the caller, hook.Run, drops the error (R9), so a
// failed write never stops an answer (#940).
func TestRecordReturnsItsWriteErrorAndWritesOnlyForASkeinSession(t *testing.T) {
	var got []event.Event
	d := Deps{Runtime: "rt", Env: Env{Project: "acme", Agent: "builder-2", PID: 4711}, Record: func(_ paths.Dirs, e event.Event) error { got = append(got, e); return nil }}
	ev := spec.Event{Kind: EvPostToolUse, Session: "s1", Tool: "Bash", ToolUse: "t1", Result: &spec.ToolResult{Bytes: 12, OK: true}}
	if err := Record(context.Background(), ev, d); err != nil || len(got) != 1 {
		t.Fatalf("err %v, %d lines", err, len(got))
	}
	if l := got[0]; l.Kind != event.ToolAfter || l.Native != "" || l.Runtime.Name != "rt" || l.Proc == nil || l.Proc.PID != 4711 || l.Data["tool"] != "Bash" || l.Data["ok"] != true {
		t.Errorf("%+v", l)
	}
	boom := errors.New("disk full")
	d.Record = func(paths.Dirs, event.Event) error { return boom }
	if err := Record(context.Background(), ev, d); !errors.Is(err, boom) {
		t.Errorf("err %v", err)
	}
	d.Env = Env{}
	if err := Record(context.Background(), ev, d); err != nil {
		t.Errorf("a session skein did not start: %v", err)
	}
	d.Env, d.Record = Env{Project: "acme", Agent: "builder-2"}, nil
	if err := Record(context.Background(), ev, d); err != nil {
		t.Errorf("no spool: %v", err)
	}
}

// From reads a sender only from the wrapper, and Why is D11's attention
// reason for each Notification type: what the hook package's golden of
// every event does not reach (D5, D11).
func TestFromAndWhyReadWhatTheyAreGiven(t *testing.T) {
	if From("take #42") != "" || Why("idle_prompt") != "idle" || Why("agent_needs_input") != "question" || Why("elicitation_dialog") != "elicitation" || Why("x") != "x" {
		t.Error("From or Why")
	}
}

// A failed turn's why is its error's type, and another account's session's
// is its own, with the type kept beside it.
//
// What it costs when this fails: a switched session's turn reads as any
// failed one, and no one is told that it waits on a person.
func TestAFailedTurnsWhyNamesAnotherAccountsSession(t *testing.T) {
	t.Parallel()
	ev := spec.Event{Error: "invalid_request"}
	if d := dataOf(EvStopFailure, ev); d["why"] != "invalid_request" {
		t.Errorf("%v", d)
	}
	ev.OtherAccount = true
	if d := dataOf(EvStopFailure, ev); d["why"] != contract.TurnAccount || d["error"] != "invalid_request" {
		t.Errorf("%v", d)
	}
}
