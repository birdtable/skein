//go:build cgo

package store

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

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
	var mu sync.Mutex
	var told [][]string
	w.Announce(func(tables []string) { mu.Lock(); told = append(told, slices.Clone(tables)); mu.Unlock() })
	took := func() [][]string { mu.Lock(); defer mu.Unlock(); out := told; told = nil; return out }

	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	row := spec.AgentState{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentRunning, Launcher: "tmux", Since: at, Seen: at}
	if err := w.PutAgentState(ctx, row); err != nil {
		t.Fatal(err)
	}
	if got := took(); !slices.EqualFunc(got, [][]string{{"agent_state"}}, slices.Equal) {
		t.Errorf("a row put: told %q", got)
	}
	if err := w.SeeAgent(ctx, "acme", "box", "builder-2", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := took(); !slices.EqualFunc(got, [][]string{{"agent_state"}}, slices.Equal) {
		t.Errorf("a sign of life: told %q", got)
	}
	if err := w.SeeAgent(ctx, "acme", "box", "lead", at); !errors.Is(err, spec.ErrNoAgentState) {
		t.Fatalf("a sign of life of no row: %v", err)
	}
	if err := w.PutHostTimer(ctx, spec.HostTimer{}); err == nil {
		t.Fatal("an empty timer was taken")
	}
	if got := took(); len(got) != 0 {
		t.Errorf("a failed write and a refused one: told %q", got)
	}
	w.Announce(nil)
	if err := w.PutAgentState(ctx, row); err != nil {
		t.Fatal(err)
	}
	if got := took(); len(got) != 0 {
		t.Errorf("after Announce(nil): told %q", got)
	}
}
