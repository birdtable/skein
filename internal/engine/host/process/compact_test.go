package process

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// compactDB is a swept fleet whose compaction answers got and err, counting
// the times it is asked.
type compactDB struct {
	sweptDB
	got   spec.Compacted
	err   error
	asked *int
}

func (d compactDB) Compact(context.Context, spec.CompactRule) (spec.Compacted, error) {
	*d.asked++
	return d.got, d.err
}

// A fleet whose sweep deleted rows is compacted, and its ledger says what
// that gave back, or that it failed and left the file as it was; a sweep
// that deleted nothing compacts nothing.
//
// What it costs when this fails: the rows a sweep deletes stay on the disk
// for good, or a failed compaction is said nowhere.
func TestASweepThatDeletedRowsCompactsTheFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		deleted int64
		got     spec.Compacted
		err     error
		asked   int
		reason  string
	}{
		{"rows went", 5, spec.Compacted{Before: 400, After: 100, Blocks: 8, Free: 6, Replayed: 3}, nil, 1,
			"400 bytes to 100, 6 of 8 blocks were free; 3 statements run again on the copy"},
		{"its compaction failed", 5, spec.Compacted{Before: 400, Blocks: 8, Free: 6}, errors.New("the copy's calls holds 3 rows where the database's holds 4"), 1,
			"not compacted, the file left as it was: the copy's calls holds 3 rows"},
		{"too few blocks free", 5, spec.Compacted{Skipped: "1 of its 8 blocks are free, under 25%"}, nil, 1,
			"not compacted: 1 of its 8 blocks are free, under 25%"},
		{"no row went", 0, spec.Compacted{}, nil, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dbs := &chains{opened: &opened{}, lines: map[string][]ledger.Line{}}
			var cutoffs []time.Time
			asked := 0
			db := compactDB{all: dbs, name: "acme", cutoffs: &cutoffs,
				swept: []spec.Swept{{Table: "events", Deleted: tc.deleted}}, got: tc.got, err: tc.err, asked: &asked}
			var said []string
			f := NewFleets(time.Now)
			f.dbs["acme"] = db
			c := Config{Machine: "box", Swept: ledger.SweptLine, Compacted: ledger.CompactedLine,
				Say: func(format string, a ...any) { said = append(said, format) },
				Sweep: func(string) (spec.SweepRule, error) {
					return spec.SweepRule{KeepDays: 30, From: "machine.toml [store] keep_days", Every: 24 * time.Hour}, nil
				}}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			f.sweeping(ctx, c, time.Now)
			if asked != tc.asked {
				t.Fatalf("compacted %d times, want %d", asked, tc.asked)
			}
			var compacted []ledger.Line
			for _, l := range dbs.lines["acme"] {
				if l.Action == ledger.Compacted {
					compacted = append(compacted, l)
				}
			}
			if tc.reason == "" {
				if len(compacted) != 0 {
					t.Errorf("the ledger says %+v", compacted)
				}
				return
			}
			if len(compacted) != 1 || !strings.Contains(compacted[0].Reason, tc.reason) || compacted[0].By != "engine" {
				t.Errorf("the ledger says %+v, want a line saying %q", compacted, tc.reason)
			}
			if failed := tc.err != nil; failed != (len(said) == 1 && strings.Contains(said[0], "not compacted")) {
				t.Errorf("the Engine's log says %q", said)
			}
		})
	}
}

// machineEdges is the machine's database: a sweep of its calls deletes
// deleted rows, and its compaction answers err, counting the times it is
// asked.
type machineEdges struct {
	deleted int64
	err     error
	asked   *int
}

func (machineEdges) Close() error { return nil }

func (d machineEdges) SweepEdges(context.Context, time.Time, time.Time) ([]spec.Swept, error) {
	return []spec.Swept{{Table: "edges", Deleted: d.deleted}}, nil
}

func (d machineEdges) Compact(context.Context, spec.CompactRule) (spec.Compacted, error) {
	*d.asked++
	return spec.Compacted{}, d.err
}

// The machine's database is compacted after a sweep of its calls deleted
// rows, a failure said in the Engine's log; a sweep that deleted nothing
// compacts nothing.
//
// What it costs when this fails: the machine's file, which every fleet's
// calls and the runs share, keeps every row its sweep deleted on the disk.
func TestASweepOfTheMachinesCallsCompactsItsFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		deleted int64
		err     error
		asked   int
		said    int
	}{
		{"rows went", 5, nil, 1, 0},
		{"its compaction failed", 5, errors.New("no room"), 1, 1},
		{"no row went", 0, nil, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			asked := 0
			f := NewFleets(time.Now)
			f.machine = machineEdges{deleted: tc.deleted, err: tc.err, asked: &asked}
			var said []string
			c := Config{Machine: "box", Say: func(format string, a ...any) { said = append(said, format) },
				Sweep: func(string) (spec.SweepRule, error) {
					return spec.SweepRule{Every: 24 * time.Hour, EdgeOKDays: 30, EdgeFailedDays: 90}, nil
				}}
			f.sweepMachine(t.Context(), c, map[string]time.Time{}, time.Now)
			if asked != tc.asked {
				t.Fatalf("compacted %d times, want %d", asked, tc.asked)
			}
			if len(said) != tc.said || (tc.said == 1 && !strings.Contains(said[0], "not compacted")) {
				t.Errorf("the Engine's log says %q", said)
			}
		})
	}
}
