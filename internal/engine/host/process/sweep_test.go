package process

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// notedDB is a fleet's database whose inbox needs the notes in needed.
type notedDB struct {
	fleetDB
	needed map[string]bool
}

func (d notedDB) NoteNeeded(_ context.Context, path string, _ time.Time) (bool, error) {
	return d.needed[path], nil
}

// notes are a fleet's long notes' files: those Old names, and those removed.
type notes struct {
	old     []string
	removed []string
}

func (n *notes) Old(string, time.Time) ([]string, error) { return n.old, nil }
func (n *notes) Remove(p string) error                   { n.removed = append(n.removed, p); return nil }

// A long note's file no note needs is removed, one a note needs is kept,
// and under a rule that can't be read none is removed.
//
// What it costs when this fails: a note's agent finds its text gone, or the
// files stay on the disk for good.
func TestTheEngineRemovesTheNotesFilesNoNoteNeeds(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		unread error
		want   []string
	}{
		"a rule":          {nil, []string{"/s/done.md"}},
		"a rule not read": {errors.New("unreadable"), nil},
	} {
		n := &notes{old: []string{"/s/done.md", "/s/held.md"}}
		f := NewFleets(time.Now)
		f.dbs["acme"] = notedDB{needed: map[string]bool{"/s/held.md": true}}
		c := Config{Notes: n, Sweep: func(string) (spec.SweepRule, error) {
			return spec.SweepRule{Every: 24 * time.Hour, NoteKeepDays: 7}, tc.unread
		}}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		f.sweepingNotes(ctx, c, time.Now)
		if !slices.Equal(n.removed, tc.want) {
			t.Errorf("%s: removed %v, want %v", name, n.removed, tc.want)
		}
	}
}

// The databases an engine holds are the machine's, first and named for no
// fleet, and then each fleet's by name; one that holds none names none.
//
// What it costs when this fails: a fleet is swept under another's name, or
// an engine whose machine's database did not open sweeps a nil one.
func TestTheHeldDatabasesAreTheMachinesAndThenEachFleets(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	if got := f.Held(); len(got) != 0 {
		t.Errorf("an engine with no database open holds %+v", got)
	}
	f.machine = &machineDB{}
	f.dbs["tidy"], f.dbs["acme"] = notedDB{}, notedDB{}
	var got []string
	for _, h := range f.Held() {
		got = append(got, h.Name+" of "+h.Fleet)
	}
	if want := []string{"machine of ", "fleet-acme of acme", "fleet-tidy of tidy"}; !slices.Equal(got, want) {
		t.Errorf("held %q, want %q", got, want)
	}
}

// tidier is an upkeep that tidies while it is true.
type tidier bool

func (tidier) Sweep(context.Context, spec.HeldDatabases)   {}
func (tidier) Measure(context.Context, spec.HeldDatabases) {}
func (t tidier) Tidying() bool                             { return bool(t) }

// The engine's data is being cleaned while its upkeep sweeps, and not once
// it has ended or where there is none.
//
// What it costs when this fails: the engine rests under a compaction.
func TestTheEngineTidiesWhileItsUpkeepSweeps(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	if !f.tidies(Config{Upkeep: tidier(true)}) || f.tidies(Config{Upkeep: tidier(false)}) || f.tidies(Config{}) {
		t.Error("tidies does not follow the upkeep's own answer")
	}
}
