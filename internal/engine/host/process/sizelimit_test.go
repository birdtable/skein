package process

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// sizedDB is a chained fleet that holds a row an hour, per bytes each: its
// sweep deletes the rows written before the cut-off, noting each cut-off,
// and its used bytes are what the rows left hold.
type sizedDB struct {
	chainDB
	rows    *[]time.Time
	per     int64
	cutoffs *[]time.Time
}

func (d sizedDB) Sweep(_ context.Context, cutoff time.Time) ([]spec.Swept, error) {
	*d.cutoffs = append(*d.cutoffs, cutoff)
	before := len(*d.rows)
	*d.rows = slices.DeleteFunc(*d.rows, func(at time.Time) bool { return at.Before(cutoff) })
	return []spec.Swept{{Table: "events", Cutoff: cutoff, Deleted: int64(before - len(*d.rows))}}, nil
}

func (d sizedDB) UsedBytes(context.Context) (int64, error) { return int64(len(*d.rows)) * d.per, nil }

// sizeCase sweeps acme once, holding 30 days of a row an hour at 1 MiB a
// row (720 MiB), under keepDays and maxBytes: the cut-offs its sweep was
// asked for, the bytes it holds after, and its ledger.
func sizeCase(t *testing.T, keepDays int, maxBytes int64) (cutoffs []time.Time, used int64, lines []ledger.Line, at time.Time) {
	t.Helper()
	at = time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	var rows []time.Time
	for h := range 30 * 24 {
		rows = append(rows, at.Add(-time.Duration(h)*time.Hour))
	}
	dbs := &chains{opened: &opened{}, lines: map[string][]ledger.Line{}}
	db := sizedDB{all: dbs, name: "acme", rows: &rows, per: 1 << 20, cutoffs: &cutoffs}
	f := NewFleets(func() time.Time { return at })
	f.dbs["acme"] = db
	c := Config{Machine: "box", Swept: ledger.SweptLine, Databases: sizedDatabases{sizer: sizer{"fleet-acme": 720 << 20}},
		Sweep: func(string) (spec.SweepRule, error) {
			return spec.SweepRule{KeepDays: keepDays, From: "the default", Every: 24 * time.Hour, MaxBytes: maxBytes}, nil
		}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f.sweeping(ctx, c, func() time.Time { return at })
	used, _ = db.UsedBytes(t.Context())
	return cutoffs, used, dbs.lines["acme"], at
}

// A database whose file is past its size limit has its oldest rows deleted
// in one sweep until what it holds is under the limit, newest kept, and its
// ledger says the size limit took them; the compaction after gives the
// file that back.
//
// What it costs when this fails: a database grows past what the operator
// set, as the machine's did to 622 MB, and only its age limit ever
// shrinks it.
func TestADatabasePastItsSizeLimitShrinksUnderItInOneSweep(t *testing.T) {
	t.Parallel()
	cutoffs, used, lines, at := sizeCase(t, 400, 256<<20)
	if used > 256<<20 || used == 0 {
		t.Fatalf("after one sweep acme holds %d MiB, want under 256 MiB and its newest rows kept", used>>20)
	}
	if len(cutoffs) < 2 || !cutoffs[0].Equal(at.AddDate(0, 0, -400)) {
		t.Errorf("cut-offs %v: want the age limit's first, then the size limit's", cutoffs)
	}
	said := false
	for _, l := range lines {
		said = said || strings.Contains(l.Reason, "the size limit, its file past 256 MiB")
	}
	if !said {
		t.Errorf("the ledger %+v does not say the size limit deleted rows", lines)
	}
}

// Under its size limit, or with none (max_size = "unlimited"), a sweep
// deletes only what the age limit says; with neither (keep_days = 0 too),
// it deletes nothing.
//
// What it costs when this fails: a database under its limit loses rows its
// keep_days keeps, or "unlimited" deletes anyway.
func TestTheAgeLimitAloneHoldsUnderTheSizeLimitAndWithNone(t *testing.T) {
	t.Parallel()
	for name, max := range map[string]int64{"under the limit": 1 << 30, "unlimited": 0} {
		cutoffs, used, _, at := sizeCase(t, 400, max)
		if want := []time.Time{at.AddDate(0, 0, -400)}; !slices.Equal(cutoffs, want) || used != 720<<20 {
			t.Errorf("%s: cut-offs %v and %d MiB kept, want only %v and all 720 MiB", name, cutoffs, used>>20, want)
		}
	}
	if cutoffs, used, _, _ := sizeCase(t, 0, 0); len(cutoffs) != 0 || used != 720<<20 {
		t.Errorf("both unlimited: cut-offs %v and %d MiB kept, want none and all 720 MiB", cutoffs, used>>20)
	}
}
