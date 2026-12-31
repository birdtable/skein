//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's writer tells Announce's func, before a write's caller hears it
// committed, the tables its writes moved: agent_state for a row put and for
// a sign of life, once a commit. A write that is refused or fails moves
// nothing; a write of a table that names none tells nothing; after
// Announce(nil) nothing is told.
//
// What it costs when this fails: the Engine's stream says nothing of a row
// that moved, so the view shows it only at its next poll, or says a table
// moved that did not.
func TestAWriterAnnouncesTheTablesItsCommitsMoved(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenFleetWriter(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	took := listen(w)

	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	row := spec.AgentState{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentRunning, Launcher: "tmux", Since: at, Seen: at}
	if err := w.PutAgentState(ctx, row); err != nil {
		t.Fatal(err)
	}
	state := [][]spec.Moved{{{Table: "agent_state"}}}
	if got := took(); !slices.EqualFunc(got, state, slices.Equal) {
		t.Errorf("a row put: told %v", got)
	}
	if err := w.SeeAgent(ctx, "acme", "box", "builder-2", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := took(); !slices.EqualFunc(got, state, slices.Equal) {
		t.Errorf("a sign of life: told %v", got)
	}
	if err := w.SeeAgent(ctx, "acme", "box", "lead", at); !errors.Is(err, spec.ErrNoAgentState) {
		t.Fatalf("a sign of life of no row: %v", err)
	}
	if err := w.PutHostTimer(ctx, spec.HostTimer{}); err == nil {
		t.Fatal("an empty timer was taken")
	}
	if got := took(); len(got) != 0 {
		t.Errorf("a failed write and a refused one: told %v", got)
	}
	w.Announce(nil)
	if err := w.PutAgentState(ctx, row); err != nil {
		t.Fatal(err)
	}
	if got := took(); len(got) != 0 {
		t.Errorf("after Announce(nil): told %v", got)
	}
}

// A ledger line is told as a move of the ledger with its agent and action,
// and an event as a move of the events with its agent, kind and time, and a
// session's start with its source, so the
// worker's watch tells a start from a tool call without reading a row. A
// line refused as no next link is told nothing, and a write made again
// alone after its batch rolled back is told once, for the try that
// committed.
//
// What it costs when this fails: the watch runs a round for every tool
// call of every agent, as it did on the ledger's poll, or misses a stop, a
// start or a park the plan reads, until the safety round.
func TestAWriterNamesTheAgentAndWhatEachLineAndEventMoved(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenFleetWriter(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	took := listen(w)

	h, err := w.Append(ctx, sealed(t, "acme", 1, "started", ledger.Genesis))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := took(), [][]spec.Moved{{{Table: "ledger", Agent: "builder-2", What: "started", Machine: "box", Line: 1}}}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("a ledger line: told %v, want %v", got, want)
	}
	if _, err := w.Append(ctx, sealed(t, "acme", 5, "parked", h.Hash)); err == nil {
		t.Fatal("a line that is not the next link was taken")
	}
	if got := took(); len(got) != 0 {
		t.Errorf("a refused line: told %v", got)
	}
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	for i, kind := range []string{spec.SpoolToolBefore, spec.SpoolToolBefore, spec.SpoolTurnEnd, spec.SpoolSessionStart} {
		e := spec.SpoolEvent{ID: "e" + strconv.Itoa(i), TS: at, Project: "acme", Agent: "hub", Kind: kind, Src: "hook", Data: map[string]any{"source": spec.SourceCompact}}
		if err := w.PutEvent(ctx, e, nil); err != nil {
			t.Fatal(err)
		}
	}
	tool, end := spec.Moved{Table: "events", Agent: "hub", What: spec.SpoolToolBefore, At: at}, spec.Moved{Table: "events", Agent: "hub", What: spec.SpoolTurnEnd, At: at}
	start := spec.Moved{Table: "events", Agent: "hub", What: spec.SpoolSessionStart, At: at, Source: spec.SourceCompact}
	if got, want := took(), [][]spec.Moved{{tool}, {tool}, {end}, {start}}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("four events: told %v, want %v", got, want)
	}

	var next spec.Head
	batch := []job{
		{w: appendWrite(sealed(t, "acme", 2, "closed", h.Hash), &next), err: make(chan error, 1)},
		{w: func(context.Context, *sql.Tx) error { return errors.New("refused") }, err: make(chan error, 1)},
	}
	w.commitWrites(batch)
	if err := <-batch[0].err; err != nil {
		t.Fatalf("the line made again alone: %v", err)
	}
	if got, want := took(), [][]spec.Moved{{{Table: "ledger", Agent: "builder-2", What: "closed", Machine: "box", Line: 2}}}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("a line whose batch rolled back: told %v, want %v once", got, want)
	}

	line := []byte(`{"project":"acme","machine":"box","agent":"hub","action":"watch","at":"2026-12-07T09:00:00Z"}`)
	batch = []job{{w: recordWrite("acme", line, nil), err: make(chan error, 1)}, {w: recordWrite("acme", line, nil), err: make(chan error, 1)}}
	w.commitWrites(batch)
	if got, want := took(), [][]spec.Moved{{{Table: "ledger", Agent: "hub", What: "watch", Machine: "box", Line: 4}}}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("two lines alike in one commit: told %v, want %v, the last one's place", got, want)
	}
}

// listen has w tell each commit's moves to the func it returns, which hands
// what was told since it was last called.
func listen(w *Writer) func() [][]spec.Moved {
	var mu sync.Mutex
	var told [][]spec.Moved
	w.Announce(func(moved []spec.Moved) { mu.Lock(); told = append(told, slices.Clone(moved)); mu.Unlock() })
	return func() [][]spec.Moved { mu.Lock(); defer mu.Unlock(); out := told; told = nil; return out }
}
