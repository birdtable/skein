package upkeep

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// sizesDB is the machine's database, which keeps the sizes put in it.
type sizesDB struct{ rows *[]string }

func (sizesDB) Close() error { return nil }

func (d sizesDB) PutDatabaseSize(_ context.Context, s spec.DatabaseSize) error {
	*d.rows = append(*d.rows, fmt.Sprintf("%s %s %s %s %d %s", s.Machine, s.Database, s.Day.Format("01-02"), s.MeasuredAt.Format("15:04"), s.Bytes, s.Unread))
	return nil
}

func (sizesDB) DatabaseSizes(context.Context, string, time.Time) ([]spec.DatabaseSize, error) {
	return nil, nil
}

// A measure writes one row a database, the machine's and each held
// fleet's, and a size that can't be read is kept unread, never 0. A program
// that holds no machine's database keeps none and says so.
//
// What it costs when this fails: doctor's growth reads a database it can't
// measure as empty.
func TestEachDatabaseIsMeasured(t *testing.T) {
	t.Parallel()
	var rows, said []string
	fleets := held{{Name: "fleet-acme", Fleet: "acme"}, {Name: "fleet-tidy", Fleet: "tidy"}}
	k := &Keeper{Host: "box", Disk: disk{sizer: sizer{"machine": 100, "fleet-acme": 2048}},
		Now: func() time.Time { return time.Date(2026, 12, 8, 9, 30, 0, 0, time.UTC) },
		Say: func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	k.Measure(ctx, append(machineOf(sizesDB{rows: &rows}), fleets...))
	want := []string{"box machine 12-08 09:30 100 ", "box fleet-acme 12-08 09:30 2048 ", "box fleet-tidy 12-08 09:30 0 no such file"}
	if !slices.Equal(rows, want) || len(said) != 0 {
		t.Errorf("kept %q and said %q, want %q", rows, said, want)
	}
	k.Measure(ctx, fleets)
	if len(rows) != len(want) || len(said) != 1 || !strings.Contains(said[0], "no machine's database open") {
		t.Errorf("with no machine's database: %d rows kept, said %q", len(rows), said)
	}
}

// Without a Disk, or this machine's name, a Keeper does not measure:
// Measure returns at once.
func TestNoDiskMeasuresNothing(t *testing.T) {
	t.Parallel()
	var rows []string
	db := machineOf(sizesDB{rows: &rows})
	(&Keeper{Host: "box"}).Measure(t.Context(), db)
	(&Keeper{Disk: disk{sizer: sizer{"machine": 1}}}).Measure(t.Context(), db)
	if len(rows) != 0 {
		t.Errorf("measured %q, want none", rows)
	}
}
