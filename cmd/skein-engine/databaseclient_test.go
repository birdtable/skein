//go:build cgo

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/answer"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// asks are what both ways to a database can be asked, the Go calls and the
// messages.
type asks interface {
	bindingAsks
	fleetAsks
	spec.LaunchRows
	spec.InstanceLister
	spec.WaitRecord
	spec.ProbeRecord
	spec.HostTimers
	spec.EngineRuns
}

type bindingAsks interface {
	PutBinding(context.Context, spec.Binding) error
	Binding(context.Context, string, string) (spec.Binding, error)
	spec.BindingLister
}

type fleetAsks interface {
	Projects(context.Context) ([]spec.ProjectEntry, error)
	PutProject(context.Context, spec.ProjectEntry) error
	LedgerLines(context.Context, string, io.Writer) error
	Report(context.Context, spec.ReportAsk) ([]spec.ReportAgent, error)
}

// The same asks come to the same over the Go calls and over the messages.
//
// What it costs when this fails: the Engine reads something else from
// skein-database than it did from the store in its own process.
func TestTheMessagesComeToWhatTheCallsDo(t *testing.T) {
	t.Parallel()
	open := func() *store.Writer {
		w, err := store.OpenWriter(t.Context(), filepath.Join(isolate.TempDir(t), "db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	}
	direct, behind := open(), open()
	client := databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		return answer.Message(ctx, behind, m), nil
	}, "run-1")
	want, got := everyAsk(t, direct), everyAsk(t, client)
	for i := range want {
		if !reflect.DeepEqual(want[i], got[i]) {
			t.Errorf("ask %d: by call %+v, by message %+v", i, want[i], got[i])
		}
	}
}

// A database answers every message, by its name.
//
// What it costs when this fails: the client sends a message the database
// has no method for, and the Engine learns it at the first use.
func TestADatabaseAnswersEveryMessage(t *testing.T) {
	t.Parallel()
	w, err := store.OpenWriter(t.Context(), filepath.Join(isolate.TempDir(t), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	for _, name := range append(spec.DatabaseReads(), spec.DatabaseWrites()...) {
		a := answer.Message(t.Context(), w, spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: name})
		if a.Refused != nil && strings.Contains(a.Refused.Text, "does not answer") {
			t.Errorf("%s: %s", name, a.Refused.Text)
		}
	}
}

// A write sent again, after its answer was lost, is stored once.
//
// What it costs when this fails: a resend writes an old row over a newer one,
// or brings back a row that was removed since.
func TestAWriteSentTwiceIsStoredOnce(t *testing.T) {
	t.Parallel()
	w, err := store.OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	var sent []spec.DatabaseMessage
	client := databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		sent = append(sent, m)
		return answer.Message(ctx, w, m), nil
	}, "run-1")
	wait := spec.Wait{Agent: "hub", Repo: "acme/tidy", Ref: "main",
		Since: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Until: time.Date(2026, 1, 2, 4, 4, 5, 0, time.UTC)}
	if err := client.PutWait(t.Context(), "acme", wait); err != nil {
		t.Fatal(err)
	}
	if err := client.RemoveWait(t.Context(), "acme", wait); err != nil {
		t.Fatal(err)
	}
	if a := answer.Message(t.Context(), w, sent[0]); a.Refused != nil {
		t.Fatalf("the put sent again: %+v", a.Refused)
	}
	left, err := w.Waits(t.Context(), "acme")
	if err != nil || len(left) != 0 {
		t.Errorf("the put sent again left %+v (%v), want none: it was stored before the remove", left, err)
	}
	// the same words as a message of their own are a write of their own
	if err := client.PutWait(t.Context(), "acme", wait); err != nil {
		t.Fatal(err)
	}
	if left, err = w.Waits(t.Context(), "acme"); err != nil || len(left) != 1 {
		t.Errorf("a new put left %+v (%v), want the one wait", left, err)
	}
}

// everyAsk writes a row of each kind and reads it back, and is what each ask
// answered.
func everyAsk(t *testing.T, db asks) (out []any) {
	t.Helper()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	say := func(v ...any) {
		for i, x := range v {
			if err, ok := x.(error); ok {
				v[i] = err.Error()
				if errors.Is(err, spec.ErrNoBinding) {
					v[i] = "no binding: " + err.Error()
				}
			}
		}
		out = append(out, v)
	}
	// none yet, and a row the record refuses
	say(db.Binding(ctx, "acme", "hub"))
	say(db.PutBinding(ctx, spec.Binding{}))
	say(db.PutBinding(ctx, spec.Binding{Project: "acme", Agent: "hub", SessionID: "s-1", At: at}))
	say(db.Binding(ctx, "acme", "hub"))
	say(db.Bindings(ctx, "acme"))
	wait := spec.Wait{Agent: "hub", Repo: "acme/web", Ref: "a1", Since: at}
	say(db.PutWait(ctx, "acme", wait))
	say(db.Waits(ctx, "acme"))
	say(db.RemoveWait(ctx, "acme", wait))
	say(db.Waits(ctx, "acme"))
	say(db.PutLaunch(ctx, spec.Launch{Project: "acme", Agent: "hub", Session: "s-1", At: at}))
	say(db.Launch(ctx, "acme", "hub"))
	say(db.Launch(ctx, "acme", "none"))
	say(db.PutInstance(ctx, spec.Instance{Project: "acme", Name: "builder-2", Kind: "builder", At: at}))
	say(db.Instance(ctx, "acme", "builder-2"))
	say(db.Instances(ctx, "acme"))
	say(db.PutProject(ctx, spec.ProjectEntry{Name: "acme", File: "relative"}))
	say(db.Projects(ctx))
	say(db.PutEngineRun(ctx, spec.EngineRun{}))
	say(db.RunsOfEngine(ctx, "box"))
	say(db.PutProbe(ctx, "acme", spec.ProbeState{}))
	say(db.Probes(ctx, "acme"))
	say(db.HostTimers(ctx, "acme", "box"))
	say(db.DropHostTimer(ctx, "acme", "box", "hub", "wake", "a1"))
	var ledger bytes.Buffer
	say(db.LedgerLines(ctx, "box", &ledger))
	say(ledger.String())
	say(db.Report(ctx, spec.ReportAsk{}))
	return out
}
