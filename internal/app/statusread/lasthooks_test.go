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
		l := LastHooks{
			Reads: func(string) spec.EngineReads { return lastRead{read: c.read} },
		}
		got, err := l.For("tidy")(t.Context(), nil, time.Time{}, time.Now())
		if len(got) != c.want || (err == nil) != (c.want == 1) {
			t.Errorf("%s: %+v %v, want %d rows", c.name, got, err, c.want)
		}
	}
}

// A session whose turn start has no row, its send failed and the event kept
// unsent, has none of its rows read, one kept while the rows are read too;
// the others' stand.
//
// What it costs when this fails: an agent whose turn start was dropped reads
// as idle from the row before it.
func TestASessionWithAnUnsentEventHasNoRowsRead(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	hold := func(session string) {
		if _, err := unsent.Hold(state, unsent.Filled(spec.SpoolEvent{Project: "tidy", Session: session, Kind: "turn.start", Src: "hook"})); err != nil {
			t.Error(err)
		}
	}
	hold("s1")
	rows := []spec.LastHook{{Session: "s1"}, {Session: "s2"}, {Session: "s3"}}
	l := LastHooks{State: state, Reads: func(string) spec.EngineReads {
		return lastRead{read: func(context.Context) ([]spec.LastHook, error) { hold("s2"); return rows, nil }}
	}}
	got, err := l.For("tidy")(t.Context(), nil, time.Time{}, time.Now())
	if err != nil || len(got) != 1 || got[0].Session != "s3" || rows[0].Session != "s1" {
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
	rows, err := l.For("tidy")(t.Context(), nil, time.Time{}, time.Now())
	if len(rows) != 0 || err == nil || strings.Contains(err.Error(), engineSilent) {
		t.Errorf("read %+v, %v, want no rows and a reason of the marks' own", rows, err)
	}
}

// An agent's older session does not speak for a newer one with an event
// that has no row, whether or not the newer one has any row, and a row later
// than the event still stands. An event of no session, such as skein's record
// of a notice, holds back no row.
//
// What it costs when this fails: a past moment shows an agent idle from the
// session before the one it was working in.
func TestAnOlderSessionDoesNotSpeakForOneWithNoRow(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	row := func(agent, session string, minute int) spec.LastHook {
		return spec.LastHook{Agent: agent, Session: session, At: at.Add(time.Duration(minute) * time.Minute)}
	}
	state := isolate.TempDir(t)
	for _, e := range []spec.SpoolEvent{
		{ID: "a", Agent: "hub", Session: "hub-new", TS: at.Add(-time.Minute)},
		{ID: "b", Agent: "lead", Session: "lead-new", TS: at.Add(time.Hour)},
		{ID: "c", Agent: "builder", Session: "builder-old", TS: at.Add(-9 * time.Minute)},
		{ID: "d", Agent: "builder", TS: at.Add(-time.Minute)},
	} {
		e.Project = "tidy"
		if _, err := unsent.Hold(state, e); err != nil {
			t.Fatal(err)
		}
	}
	rows := []spec.LastHook{
		row("hub", "hub-old", -5),                                // the newer session has no row at all
		row("lead", "lead-old", -5), row("lead", "lead-new", -2), // its event with no row is after the moment
		row("builder", "builder-new", -5),
	}
	l := LastHooks{State: state, Reads: func(string) spec.EngineReads {
		return lastRead{read: func(context.Context) ([]spec.LastHook, error) { return rows, nil }}
	}}
	got, err := l.For("tidy")(t.Context(), nil, time.Time{}, at)
	if err != nil || len(got) != 1 || got[0].Session != "builder-new" {
		t.Errorf("read %+v %v, want builder-new's alone", got, err)
	}
}
