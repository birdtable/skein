//go:build cgo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/answer"
	"github.com/birdtable/skein/internal/database/store"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// resultAsks are a fleet's writes that answer with a value or with what
// stands in their way, and its events, decisions and lines, with what reads
// them back.
type resultAsks interface {
	refusingAsks
	countingAsks
	recordingAsks
}

type refusingAsks interface {
	AddNotice(context.Context, spec.Notice) error
	PutBinding(context.Context, spec.Binding) error
	MoveBinding(context.Context, string, string, string) error
	PutConfig(context.Context, spec.ConfigRow) error
	MoveConfigs(context.Context, string, string, string) error
}

type machineAsks interface {
	CountSend(context.Context, spec.SendCount) (int, error)
	HoldRoom(context.Context, spec.RoomHolding) error
	RoomHeld(context.Context, string) ([]spec.RoomHolding, error)
	PutProject(context.Context, spec.ProjectEntry) error
	ForgetProject(context.Context, string) (bool, error)
	PutMachineEvents(context.Context, []spec.SpoolEvent) error
}

type countingAsks interface {
	PutHolds(context.Context, []spec.StopHold, bool) error
	ReleaseHolds(context.Context, string, []string, string) ([]string, error)
	PutFacts(context.Context, string, []spec.FactNote, []spec.FactSweep) (spec.FactRound, error)
}

type recordingAsks interface {
	PutEvent(context.Context, spec.SpoolEvent, []byte) error
	PutEventLater(context.Context, spec.SpoolEvent, []byte) error
	PutEvents(context.Context, []spec.EventPut) error
	PutEventsLater(context.Context, []spec.EventPut) error
	PutDecision(context.Context, spec.Decision) error
	DenyDecision(context.Context, spec.Decision) error
	RecordLine(context.Context, string, []byte) error
	SealLine(context.Context, string, []byte) ([]byte, error)
	LedgerAfter(context.Context, string, uint64, io.Writer) error
}

// The writes with a result or a refusal struct come to the same over the Go
// calls and over the messages.
//
// What it costs when this fails: the Engine is told another count, release or
// holder by skein-database than by the store in its own process.
func TestTheWritesWithAnAnswerComeToWhatTheCallsDo(t *testing.T) {
	t.Parallel()
	direct, behind := fleetWriter(t), fleetWriter(t)
	want, got := everyResult(t, direct), everyResult(t, clientOf(behind))
	machine, machineBehind := machineWriter(t), machineWriter(t)
	want = append(want, everyMachineResult(t, machine)...)
	got = append(got, everyMachineResult(t, clientOf(machineBehind))...)
	for i := range want {
		if !reflect.DeepEqual(want[i], got[i]) {
			t.Errorf("ask %d: by call %+v, by message %+v", i, want[i], got[i])
		}
	}
}

func clientOf(w *store.Writer) *databaseclient.Client {
	return databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		return answer.Message(ctx, w, m), nil
	}, "run-1")
}

// A write sent again answers as it first did, and is not made again. A ledger
// line's answer is the line, which the ledger holds, so sent again it answers
// with none.
//
// What it costs when this fails: a resend counts a send twice, says a release
// freed nobody, or puts a line on the ledger a second time.
func TestAWriteSentTwiceAnswersAsItFirstDid(t *testing.T) {
	t.Parallel()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	w := fleetWriter(t)
	var sent []spec.DatabaseMessage
	var first []spec.DatabaseAnswer
	client := databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		a := answer.Message(ctx, w, m)
		sent, first = append(sent, m), append(first, a)
		return a, nil
	}, "run-1")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(client.PutHolds(ctx, []spec.StopHold{{Project: "acme", Agent: "hub", By: "lead", Reason: "parked", At: at}}, false))
	_, err := client.ReleaseHolds(ctx, "acme", []string{"hub"}, spec.ReleaseNamed)
	check(err)
	check(client.RecordLine(ctx, "acme", []byte(`{"project":"acme","machine":"box","action":"sent","at":"2026-01-02T03:04:05Z","agent":"hub"}`)))
	check(client.PutEvent(ctx, spec.SpoolEvent{ID: "e-1", TS: at, Project: "acme", Machine: "box", Agent: "hub",
		Session: "s-1", Kind: "claude.SessionStart", Src: "hook"}, nil))
	var note spec.FactNote
	note.ID = transcriptfact.Named("", "a.jsonl", 10, []byte("0123456789"))
	note.ID.Machine, note.Path, note.To = "box", "a.jsonl", 10
	_, err = client.PutFacts(ctx, "acme", []spec.FactNote{note}, []spec.FactSweep{{Machine: "box", At: at}})
	check(err)
	ledger := func() string {
		var b bytes.Buffer
		check(w.LedgerAfter(ctx, "box", 0, &b))
		return b.String()
	}
	before := ledger()
	for i, m := range sent {
		if m.Name == sealLine {
			none, err := spec.WriteDatabaseValue([]byte(nil))
			check(err)
			first[i].Results = []json.RawMessage{none}
		}
		if a := answer.Message(ctx, w, m); !reflect.DeepEqual(a, first[i]) {
			t.Errorf("%s sent again answered %s %+v, first %s %+v", m.Name, a.Results, a.Refused, first[i].Results, first[i].Refused)
		}
	}
	// the machine's: a send counted, and a fleet forgotten
	machine := machineWriter(t)
	sent, first = nil, nil
	client = databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		a := answer.Message(ctx, machine, m)
		sent, first = append(sent, m), append(first, a)
		return a, nil
	}, "run-2")
	_, err = client.CountSend(ctx, spec.SendCount{Project: "acme", Agent: "hub", To: "lead", At: at, Window: time.Hour, Limit: 9})
	check(err)
	check(client.PutProject(ctx, spec.ProjectEntry{Name: "acme", File: "/acme/skein.toml"}))
	_, err = client.ForgetProject(ctx, "acme")
	check(err)
	for i, m := range sent {
		if m.Name == "PutProject" {
			continue // made again, it would bring back the fleet: stored once, it does not
		}
		if a := answer.Message(ctx, machine, m); !reflect.DeepEqual(a, first[i]) {
			t.Errorf("%s sent again answered %s %+v, first %s %+v", m.Name, a.Results, a.Refused, first[i].Results, first[i].Refused)
		}
	}
	if after := ledger(); after != before {
		t.Errorf("sent again, the ledger went from\n%s\nto\n%s", before, after)
	}
}

func fleetWriter(t *testing.T) *store.Writer {
	t.Helper()
	w, err := store.OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func machineWriter(t *testing.T) *store.Writer {
	t.Helper()
	w, err := store.OpenMachineWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// everyMachineResult is everyResult for the machine's database.
func everyMachineResult(t *testing.T, db machineAsks) (out []any) {
	t.Helper()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	say := answers(t, &out)
	send := spec.SendCount{Project: "acme", Agent: "hub", To: "lead", At: at, Window: time.Hour, Limit: 1}
	say(db.CountSend(ctx, send))
	send.At = at.Add(time.Minute)
	say(db.CountSend(ctx, send))
	say(db.HoldRoom(ctx, spec.RoomHolding{Machine: "box", Resource: spec.RoomMemory, Holder: "hub", Amount: 1, Since: at}))
	say(db.RoomHeld(ctx, "box"))
	say(db.PutProject(ctx, spec.ProjectEntry{Name: "acme", File: "/acme/skein.toml"}))
	say(db.ForgetProject(ctx, "acme"))
	say(db.ForgetProject(ctx, "acme"))
	say(db.PutMachineEvents(ctx, []spec.SpoolEvent{{ID: "m-1", TS: at, Kind: "cli.run.start", Src: "cli", Machine: "box"}}))
	return out
}

// answers is what adds each ask's answer to out. A table the database has
// not fails the test: both ways would say so, and nothing would be compared.
func answers(t *testing.T, out *[]any) func(...any) {
	t.Helper()
	return func(v ...any) {
		t.Helper()
		for i, x := range v {
			if err, ok := x.(error); ok {
				if strings.Contains(err.Error(), "does not exist") {
					t.Fatal(err)
				}
				v[i] = refusal(err)
			}
		}
		*out = append(*out, v)
	}
}

// everyResult makes each write and reads back what it wrote, and is what
// each answered: what stood in a refused one's way too.
func everyResult(t *testing.T, db resultAsks) (out []any) {
	t.Helper()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	say := answers(t, &out)
	refusedRows(ctx, db, at, say)
	countedRows(ctx, db, at, say)
	recordedRows(ctx, db, at, say)
	return out
}

// refusal is what an asker can tell of err.
func refusal(err error) []any {
	out := []any{err.Error(), errors.Is(err, spec.ErrNoticeExists), errors.Is(err, spec.ErrRefusedRow)}
	if e, ok := errors.AsType[*spec.NoticeTaken](err); ok {
		out = append(out, e.Held)
	}
	if e, ok := errors.AsType[*spec.BindingTaken](err); ok {
		out = append(out, e.Held)
	}
	if e, ok := errors.AsType[*spec.ConfigsTaken](err); ok {
		out = append(out, e.Held)
	}
	return out
}

func refusedRows(ctx context.Context, db refusingAsks, at time.Time, say func(...any)) {
	notice := spec.Notice{Project: "acme", Ask: "a-1", Step: 1, Channel: "ntfy", Kind: "info", To: "lead",
		Agent: "hub", Text: "look", State: "held", Due: at, Created: at}
	say(db.AddNotice(ctx, notice))
	say(db.AddNotice(ctx, notice))
	for _, agent := range []string{"hub", "lead"} {
		say(db.PutBinding(ctx, spec.Binding{Project: "acme", Agent: agent, SessionID: "s-" + agent, At: at}))
		say(db.PutConfig(ctx, spec.ConfigRow{Project: "acme", Agent: agent, Kind: spec.ConfigEffective, Key: "k",
			Body: []byte(`{}`), At: at}))
	}
	say(db.MoveBinding(ctx, "acme", "hub", "lead"))
	say(db.MoveConfigs(ctx, "acme", "hub", "lead"))
}

func countedRows(ctx context.Context, db countingAsks, at time.Time, say func(...any)) {
	say(db.PutHolds(ctx, []spec.StopHold{{Project: "acme", Agent: "hub", By: "lead", Reason: "parked", At: at}}, false))
	say(db.ReleaseHolds(ctx, "acme", []string{"hub"}, spec.ReleaseNamed))
	say(db.ReleaseHolds(ctx, "acme", nil, "nobody"))
	var note spec.FactNote
	note.ID = transcriptfact.Named("", "a.jsonl", 10, []byte("0123456789"))
	note.ID.Machine, note.Path, note.To = "box", "a.jsonl", 10
	say(db.PutFacts(ctx, "acme", []spec.FactNote{note}, []spec.FactSweep{{Machine: "box", At: at}}))
	note.From, note.To = 20, 30
	say(db.PutFacts(ctx, "acme", []spec.FactNote{note}, nil))
}

func recordedRows(ctx context.Context, db recordingAsks, at time.Time, say func(...any)) {
	event := spec.SpoolEvent{ID: "e-1", TS: at, Project: "acme", Machine: "box", Agent: "hub", Session: "s-1",
		Kind: "claude.SessionStart", Src: "hook", Data: map[string]any{"source": "startup"}}
	say(db.PutEvent(ctx, event, nil))
	event.ID = "e-2"
	say(db.PutEventLater(ctx, event, nil))
	other, bad := event, event
	other.ID, bad.ID, bad.Kind = "e-3", "e-4", ""
	say(db.PutEvents(ctx, []spec.EventPut{{Event: event}, {Event: other}}))
	say(db.PutEventsLater(ctx, []spec.EventPut{{Event: other}, {Event: bad}}))
	decision := spec.Decision{ID: "q-1", Project: "acme", Machine: "box", Outcome: spec.DecisionAllow, Asked: at}
	say(db.PutDecision(ctx, decision))
	say(db.DenyDecision(ctx, decision))
	say(db.RecordLine(ctx, "acme", []byte(`{"project":"acme","machine":"box","action":"sent","at":"2026-01-02T03:04:05Z"}`)))
	say(db.SealLine(ctx, "acme", []byte(`{"project":"acme","machine":"box","action":"sent","at":"2026-01-02T03:04:06Z"}`)))
	var ledger bytes.Buffer
	say(db.LedgerAfter(ctx, "box", 0, &ledger))
	say(ledger.String())
}
