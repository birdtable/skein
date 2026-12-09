package process

// How big each database is, measured into the machine's database (#747):
// doctor and the morning report read each one's growth from these rows.

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Sizer measures the bytes a database Databases opens takes on disk, by
// the name a backup gives it: "machine" or "fleet-<name>". A Databases that
// is no Sizer measures nothing.
type Sizer interface {
	Size(name string) (int64, error)
}

// measureEvery is how often the databases are measured. Each measure writes
// over the day's row, so a day keeps its last.
const measureEvery = time.Hour

// measuring writes the size of the machine's database and of each owned
// fleet's into the machine's database, now and every measureEvery until ctx
// ends. An engine with no Sizer or machine's name measures nothing. A
// measure that fails is said once until it changes, and the engine goes on
// (R9).
func (f *Fleets) measuring(ctx context.Context, c Config, now func() time.Time) {
	sizer, ok := c.Databases.(Sizer)
	if !ok || c.Machine == "" {
		return
	}
	tick := time.NewTicker(measureEvery)
	defer tick.Stop()
	last := ""
	for {
		err := f.measure(ctx, sizer, c.Machine, now())
		if err != nil && err.Error() != last {
			said(c.Say)("the databases' sizes are not kept: %v", err)
		}
		if last = ""; err != nil {
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// measure writes one row a database at at: its bytes, or why they could not
// be read, which is kept as unread, never 0 (R5).
func (f *Fleets) measure(ctx context.Context, sizer Sizer, machine string, at time.Time) error {
	f.mu.Lock()
	db, ok := f.machine.(spec.DatabaseSizes)
	names := slices.Sorted(maps.Keys(f.dbs))
	f.mu.Unlock()
	if !ok {
		return errors.New("this engine has no machine's database open")
	}
	var errs []error
	for _, name := range slices.Concat([]string{"machine"}, prefixed("fleet-", names)) {
		s := spec.DatabaseSize{Machine: machine, Database: name, Day: spec.SizeDay(at), MeasuredAt: at.UTC().Truncate(time.Microsecond)}
		n, err := sizer.Size(name)
		if s.Bytes = n; err != nil {
			s.Bytes, s.Unread = 0, err.Error()
		}
		errs = append(errs, db.PutDatabaseSize(ctx, s))
	}
	return errors.Join(errs...)
}

// prefixed is each of names after prefix.
func prefixed(prefix string, names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = prefix + n
	}
	return out
}

// Sizes is the databases' sizes, in the machine's database, refused where
// the engine opened none: door's Keeper.
func (f *Fleets) Sizes() (spec.DatabaseSizes, error) {
	f.mu.Lock()
	s, ok := f.machine.(spec.DatabaseSizes)
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so no database's size is kept")
	}
	return s, nil
}
