//go:build cgo

package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A startAsks is a fleet's database as a start is put into it, and an
// agent's binding with it.
type startAsks interface {
	hooks.StartRows
	PutBinding(ctx context.Context, b spec.Binding) error
}

// A between is a startAsks into which another session's binding comes right
// after a start's reading of it, once.
type between struct {
	startAsks

	comes *spec.Binding
}

func (b *between) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	got, err := b.startAsks.Binding(ctx, project, agent)
	if c := b.comes; c != nil {
		b.comes = nil
		if err := b.PutBinding(ctx, *c); err != nil {
			return spec.Binding{}, err
		}
	}
	return got, err
}

// startAt is session's start of the agent hub at ts.
func startAt(id, session string, ts time.Time) spec.SpoolEvent {
	return spec.SpoolEvent{ID: id, TS: ts, Project: "acme", Agent: "hub", Session: session, Kind: spec.SpoolSessionStart,
		Src: "hook", RunID: "run-" + session, Data: map[string]any{"source": "startup"}}
}

// A start binds its agent and is kept with the binding's run, one that comes
// late leaves the newer binding and says so in its row, one sent again
// changes nothing, and one decided over a binding another took the place of
// is decided again: the same by the store's calls and by the database's
// messages.
//
// What it costs when this fails: with the database a program of its own, a
// late start takes the agent from the session that runs it, or a start is
// refused and its agent is bound to nobody.
func TestAStartIsBoundByCallAndByMessage(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, way := range []string{"call", "message"} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			ctx, w := t.Context(), fleetWriter(t)
			var rows startAsks = w
			if way == "message" {
				rows = clientOf(w)
			}
			put := func(rows hooks.StartRows, e spec.SpoolEvent, want string) {
				t.Helper()
				if err := hooks.PutStart(ctx, rows, e, nil, nil); err != nil {
					t.Fatalf("%s: %v", e.ID, err)
				}
				if b, err := w.Binding(ctx, "acme", "hub"); err != nil || b.SessionID != want || b.RunID != "run-"+want {
					t.Errorf("after %s the hub is bound to %+v %v, want %s", e.ID, b, err, want)
				}
			}
			put(rows, startAt("e-b", "s-b", at), "s-b")
			put(rows, startAt("e-a", "s-a", at.Add(-time.Minute)), "s-b")
			next, err := w.Binding(ctx, "acme", "hub")
			if err != nil {
				t.Fatal(err)
			}
			next.SessionID, next.RunID, next.At = "s-d", "run-s-d", at.Add(time.Hour)
			put(&between{startAsks: rows, comes: &next}, startAt("e-c", "s-c", at.Add(time.Minute)), "s-d")
			put(rows, startAt("e-b", "s-b", at), "s-d")

			for id, note := range map[string]string{"e-b": "", "e-a": "kept: session s-b was bound after this start", "e-c": "kept: session s-d was bound after this start"} {
				if got := noteOf(t, w, id); got != note {
					t.Errorf("%s says of its binding %q, want %q", id, got, note)
				}
			}
		})
	}
}

// The note a start's binding leaves is left out of a row it would take past
// what a row holds, and the start is kept without it.
//
// What it costs when this fails: a start with much to say is refused for
// skein's own note, and its agent is bound to nobody.
func TestAStartWithNoRoomForItsNoteIsKeptWithoutIt(t *testing.T) {
	t.Parallel()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f := fleetOf(t, paths.Dirs{State: isolate.TempDir(t)})
	full := startAt("e-a", "s-a", at.Add(-time.Minute))
	full.Data["title"] = strings.Repeat("x", 8<<10-60)
	for _, e := range []spec.SpoolEvent{startAt("e-b", "s-b", at), full} {
		if err := f.PutEvent(ctx, e, nil); err != nil {
			t.Fatalf("%s: %v", e.ID, err)
		}
	}
	if note := noteOf(t, f.w, "e-a"); note != "" {
		t.Errorf("the full start carries the note %q", note)
	}
}

// A start's refusal brings the binding in its way whole over a message.
//
// What it costs when this fails: a start is decided again over half a
// binding, and the agent loses its step or its process.
func TestAStartsRefusalBringsTheWholeBinding(t *testing.T) {
	t.Parallel()
	pid := 7
	held := spec.Binding{Project: "acme", Agent: "hub", SessionID: "s-b", PID: &pid, PIDStart: "then", Step: 3, InTurn: true,
		At: time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC)}
	w := fleetWriter(t)
	if err := w.PutBinding(t.Context(), held); err != nil {
		t.Fatal(err)
	}
	want, err := w.Binding(t.Context(), "acme", "hub")
	if err != nil {
		t.Fatal(err)
	}
	err = clientOf(w).BindSession(t.Context(), spec.SessionBind{Event: startAt("e-c", "s-c", held.At)})
	way, ok := errors.AsType[*spec.BindingInTheWay](err)
	if !ok || way.Agent != "hub" || way.Held == nil || !reflect.DeepEqual(*way.Held, want) {
		t.Errorf("the refusal is %v bringing %+v, want hub's binding %+v", err, way, want)
	}
}

// noteOf is what the start id says in its row of its agent's binding.
func noteOf(t *testing.T, w *store.Writer, id string) string {
	t.Helper()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rows, err := w.EventsOfKind(t.Context(), "acme", spec.SpoolSessionStart, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range rows {
		if e.ID == id {
			return e.Str("binding")
		}
	}
	t.Fatalf("no start %s is kept", id)
	return ""
}
