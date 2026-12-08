package process

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// sweptDB is a chained fleet whose sweep answers swept, noting each
// cut-off it is asked for, and whose inbox needs the notes in needed.
type sweptDB struct {
	chainDB
	swept   []spec.Swept
	cutoffs *[]time.Time
	needed  map[string]bool
}

func (d sweptDB) Sweep(_ context.Context, cutoff time.Time) ([]spec.Swept, error) {
	*d.cutoffs = append(*d.cutoffs, cutoff)
	out := slices.Clone(d.swept)
	for i := range out {
		out[i].Cutoff = cutoff
	}
	return out, nil
}

func (d sweptDB) NoteNeeded(_ context.Context, path string, _ time.Time) (bool, error) {
	return d.needed[path], nil
}

// notes are a fleet's long notes' files: those Old names, and those removed.
type notes struct {
	old     []string
	removed []string
}

func (n *notes) Old(string, time.Time) ([]string, error) { return n.old, nil }
func (n *notes) Remove(p string) error                   { n.removed = append(n.removed, p); return nil }

// Each owned fleet's database is swept at its keep_days, a ledger line for
// each table naming the rule; and a long
// note's file no note needs is removed.
//
// What it costs when this fails: the Engine never sweeps, or sweeps every
// minute, or the ledger does not say what went and under which rule.
func TestTheEngineSweepsEachFleetAtItsKeepDays(t *testing.T) {
	t.Parallel()
	dbs := &chains{opened: &opened{}, lines: map[string][]ledger.Line{}}
	var cutoffs []time.Time
	db := sweptDB{chainDB: chainDB{all: dbs, name: "acme"}, cutoffs: &cutoffs,
		swept:  []spec.Swept{{Table: "events", Deleted: 5}, {Table: "steps", Deleted: 1, Waiting: 2}},
		needed: map[string]bool{"/s/held.md": true}}
	n := &notes{old: []string{"/s/done.md", "/s/held.md"}}
	day := time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)
	clock := day
	f := NewFleets(func() time.Time { return clock })
	f.dbs["acme"] = db
	c := Config{Machine: "box", Swept: ledger.SweptLine, Notes: n, Sweep: func(string) (spec.SweepRule, error) {
		return spec.SweepRule{KeepDays: 30, From: "machine.toml [store] keep_days", Config: "abc", Every: 24 * time.Hour, NoteKeepDays: 7}, nil
	}}
	once := func() {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		f.sweeping(ctx, c, func() time.Time { return clock })
	}
	once()
	if want := []time.Time{day.AddDate(0, 0, -30)}; !slices.Equal(cutoffs, want) {
		t.Fatalf("cut-offs %v, want %v", cutoffs, want)
	}
	lines := dbs.lines["acme"]
	if len(lines) != 2 || lines[0].Action != ledger.Swept || lines[0].Config != "abc" ||
		!strings.Contains(lines[0].Reason, "events: 5 rows before 2026-11-09T06:00:00Z deleted, keep_days 30 from machine.toml [store] keep_days") ||
		!strings.Contains(lines[1].Reason, "2 kept, their session has no total yet") {
		t.Errorf("the ledger says %+v", lines)
	}
	if !slices.Equal(n.removed, []string{"/s/done.md"}) {
		t.Errorf("removed %v, want only the note no one needs", n.removed)
	}
}

// A sweep of a fleet whose rule can't be read deletes nothing and says so,
// once.
//
// What it costs when this fails: a skein.toml that no longer parses sweeps
// at a default no one set for that fleet.
func TestASweepWithNoRuleDeletesNothing(t *testing.T) {
	t.Parallel()
	dbs := &chains{opened: &opened{}, lines: map[string][]ledger.Line{}}
	var cutoffs []time.Time
	f := NewFleets(time.Now)
	f.dbs["acme"] = sweptDB{chainDB: chainDB{all: dbs, name: "acme"}, cutoffs: &cutoffs}
	var told []string
	c := Config{Machine: "box", Swept: ledger.SweptLine, Say: func(format string, a ...any) { told = append(told, format) },
		Sweep: func(string) (spec.SweepRule, error) { return spec.SweepRule{KeepDays: 400}, errors.New("unreadable") }}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f.sweeping(ctx, c, time.Now)
	if len(cutoffs) != 0 || len(told) != 1 {
		t.Errorf("swept %v, told %v", cutoffs, told)
	}
}
