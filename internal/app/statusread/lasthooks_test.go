package statusread

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type lastRead struct {
	spec.EngineReads
	read func(context.Context) ([]spec.LastHook, error)
}

func (r lastRead) LastHooks(ctx context.Context, _ spec.LastHooksAsk) ([]spec.LastHook, error) {
	return r.read(ctx)
}

// A fleet has its rows, on the Engine's list or not; an Engine that refuses
// and one that never answers add none, the last within the deadline.
//
// What it costs when this fails: status hangs on a stuck Engine, or reads
// states without the hook events and does not say so.
func TestAnEngineThatDoesNotAnswerAddsNoHookRows(t *testing.T) {
	t.Parallel()
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	row := []spec.LastHook{{Session: "s1"}}
	for _, c := range []struct {
		name string
		read func(context.Context) ([]spec.LastHook, error)
		want int
	}{
		{"answers", func(context.Context) ([]spec.LastHook, error) { return row, nil }, 1},
		{"down", func(context.Context) ([]spec.LastHook, error) { return row, errors.New("down") }, 0},
		{"no answer", func(context.Context) ([]spec.LastHook, error) { <-hang; return row, nil }, 0},
	} {
		l := LastHooks{Reads: func(string) spec.EngineReads { return lastRead{read: c.read} }}
		if got := l.For("tidy")(t.Context(), nil, time.Time{}, time.Now()); len(got) != c.want {
			t.Errorf("%s: %+v, want %d rows", c.name, got, c.want)
		}
		if _, err := l.Read(t.Context(), "tidy", nil, time.Time{}, time.Now()); (err == nil) != (c.want > 0) {
			t.Errorf("%s: Read says %v", c.name, err)
		}
	}
}

// A session with an event that has no row has none of its rows read, one
// written while the rows are read too; the others' stand.
//
// What it costs when this fails: an agent whose turn start was dropped reads
// as idle from the row before it.
func TestASessionWithAnUnsentEventHasNoRowsRead(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	hold := func(session string) {
		if _, err := unsent.Hold(state, spec.SpoolEvent{ID: "e-" + session, Project: "tidy", Session: session}); err != nil {
			t.Error(err)
		}
	}
	hold("s1")
	rows := []spec.LastHook{{Session: "s1"}, {Session: "s2"}, {Session: "s3"}}
	l := LastHooks{State: state, Reads: func(string) spec.EngineReads {
		return lastRead{read: func(context.Context) ([]spec.LastHook, error) { hold("s2"); return rows, nil }}
	}}
	got := l.For("tidy")(t.Context(), nil, time.Time{}, time.Now())
	if len(got) != 1 || got[0].Session != "s3" || rows[0].Session != "s1" {
		t.Errorf("read %+v of %+v, want s3's alone", got, rows)
	}
}

// Marks that can't be listed give no rows, and the reason names them, not
// the Engine.
//
// What it costs when this fails: status reads rows it cannot check, or blames
// an Engine that answers.
func TestUnsentEventsThatCannotBeListedGiveNoRows(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	if err := os.MkdirAll(filepath.Join(state, "tidy"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "tidy", "unsent"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l := LastHooks{State: state, Reads: func(string) spec.EngineReads {
		return lastRead{read: func(context.Context) ([]spec.LastHook, error) { return []spec.LastHook{{Session: "s1"}}, nil }}
	}}
	rows, err := l.Read(t.Context(), "tidy", nil, time.Time{}, time.Now())
	if len(rows) != 0 || err == nil || strings.Contains(err.Error(), engineSilent) {
		t.Errorf("read %+v, %v, want no rows and a reason of the marks' own", rows, err)
	}
}
