package process

// The databases' upkeep settings: the engine reads them in the settings files
// and writes each database's into its row of the machine's database, where
// skein-database's upkeep reads them, and says which rows are right. It is told
// again each round, since one started again knows none.

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A settler writes the settings rows, and says once by told why it could not
// write a database's.
type settler struct {
	f    *Fleets
	c    Config
	now  func() time.Time
	told *teller
}

func newSettler(f *Fleets, c Config, now func() time.Time) *settler {
	return &settler{f: f, c: c, now: now, told: newTeller(f, c, now)}
}

// settling makes a round of the settings each Tick, and at once when settleAgain
// asks, until ctx ends. Without c.Sweep it writes none.
func (f *Fleets) settling(ctx context.Context, c Config, now func() time.Time) {
	if c.Sweep == nil {
		return
	}
	s := newSettler(f, c, now)
	tick := time.NewTicker(cmp.Or(max(c.Tick, 0), time.Minute))
	defer tick.Stop()
	for {
		right := s.round(ctx)
		if ctx.Err() != nil {
			return
		}
		if f.upkeep != nil {
			s.told.failed("skein-database is not told whose upkeep settings are right, so it sweeps none", f.upkeep.Settled(ctx, right))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-f.resettle:
		}
	}
}

// settleAgain has a round of the settings made now: the rows may be another
// copy's, as after a restore of the machine's database.
func (f *Fleets) settleAgain() {
	select {
	case f.resettle <- struct{}{}:
	default: // one is asked for already
	}
}

// round holds the row of the machine's database, and of each fleet's that is
// owned or open, to the files as they read now, and answers the databases
// whose rows it left right, by name.
func (s *settler) round(ctx context.Context) []string {
	fleets := append(s.f.ownedNames(), slices.Collect(maps.Keys(s.f.databases()))...)
	slices.Sort(fleets)
	var read []spec.UpkeepSettings
	for _, fleet := range append([]string{""}, slices.Compact(fleets)...) {
		read = append(read, s.read(fleet)) // before the databases are held open: the files may take their time
	}
	var right []string
	s.f.WhileOpen(func(open []spec.HeldDatabase) { right = s.settle(ctx, open, read) })
	return right
}

// read is the settings of fleet's database, or the machine's for "", as the
// files say them now, with why where they can't be read.
func (s *settler) read(fleet string) spec.UpkeepSettings {
	rule, err := s.c.Sweep(fleet)
	rule.NoteKeepDays = 0 // the notes' files', which sweepingNotes reads itself
	rule.Every = rule.Every.Truncate(time.Millisecond)
	out := spec.UpkeepSettings{Database: spec.DatabaseNameOf(fleet), Sweep: rule, SetAt: s.now().UTC()}
	if fleet == "" && s.c.Schedule != nil {
		var serr error
		out.Backup, serr = s.c.Schedule()
		out.Backup.Every = out.Backup.Every.Truncate(time.Millisecond)
		if serr != nil && (err == nil || serr.Error() != err.Error()) { // one file, so mostly one reason
			err = errors.Join(err, serr)
		}
	}
	if err != nil {
		out.Unread = err.Error()
	}
	return out
}

// settle writes each of read whose row says another thing, judged against the
// row and not what was last written, since a restore brings old rows back,
// and answers each database whose row is as the files say.
func (s *settler) settle(ctx context.Context, open []spec.HeldDatabase, read []spec.UpkeepSettings) (right []string) {
	var rows spec.UpkeepSettingsRows
	for _, h := range open {
		if h.Fleet == "" {
			rows, _ = h.DB.(spec.UpkeepSettingsRows) //nolint:errcheck // one that keeps none is said below
		}
	}
	if rows == nil {
		s.failed(spec.MachineDatabaseName, errors.New("no machine's database that keeps them is open"))
		return nil
	}
	held, err := rows.UpkeepSettings(ctx)
	s.failed(spec.MachineDatabaseName, err)
	if err != nil {
		return nil
	}
	for _, r := range read {
		i := slices.IndexFunc(held, func(o spec.UpkeepSettings) bool { return o.Database == r.Database })
		if r.Unread != "" {
			if i < 0 { // no values to keep, and none are made up: with no row it is not swept
				s.failed(r.Database, errors.New(r.Unread))
				continue
			}
			was := held[i]
			was.Unread, was.SetAt = r.Unread, r.SetAt
			r = was
		}
		var err error
		if i < 0 || !held[i].Same(r) {
			err = rows.PutUpkeepSettings(ctx, r)
		}
		s.failed(r.Database, err)
		if err == nil {
			right = append(right, r.Database)
		}
	}
	return right
}

// failed says once, until it changes, why the settings of database are not
// written; nil is that they are.
func (s *settler) failed(database string, err error) {
	s.told.failed("the upkeep settings of "+database+" are not written, so it is not kept in shape", err)
}
