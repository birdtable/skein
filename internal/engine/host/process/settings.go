package process

// The databases' upkeep settings: the engine reads them in the settings files
// and writes each database's into its row of the machine's database, where
// upkeep reads them.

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

// settling makes a round of the settings each Tick until ctx ends, and calls
// first once the first round that leaves the machine's row right has ended:
// upkeep begins after it, never under the rows an engine before this one
// left. Without c.Sweep it writes none, and calls first at once.
func (f *Fleets) settling(ctx context.Context, c Config, now func() time.Time, first func()) {
	if c.Sweep == nil {
		first()
		return
	}
	s := newSettler(f, c, now)
	tick := time.NewTicker(cmp.Or(max(c.Tick, 0), time.Minute))
	defer tick.Stop()
	for begun := false; ; {
		if s.round(ctx) && !begun {
			begun = true
			first()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// settledFirst are how the sweep and the backup run: each once first is
// called, on the databases whose settings are right (checked), and neither
// where ctx ends before. Without c.Sweep no settings are written, and both run
// on every database held.
func (f *Fleets) settledFirst(ctx context.Context, c Config) (sweep, backup func(loop upkeepLoop), first func()) {
	begun := make(chan struct{})
	after := func(held spec.HeldDatabases) func(upkeepLoop) {
		if c.Sweep == nil {
			held = f
		}
		return func(loop upkeepLoop) {
			select {
			case <-ctx.Done():
			case <-begun:
				loop(ctx, held)
			}
		}
	}
	return after(checked{f: f}), after(checked{f: f, anyFleet: true}), func() { close(begun) }
}

// An upkeepLoop is one of Upkeep's loops over the databases held.
type upkeepLoop = func(ctx context.Context, held spec.HeldDatabases)

// round holds the row of the machine's database, and of each fleet's that is
// owned or open, to the files as they read now, and keeps which rows it left
// right (checked). It is whether the machine's is one of them.
func (s *settler) round(ctx context.Context) bool {
	fleets := append(s.f.ownedNames(), slices.Collect(maps.Keys(s.f.databases()))...)
	slices.Sort(fleets)
	var read []spec.UpkeepSettings
	for _, fleet := range append([]string{""}, slices.Compact(fleets)...) {
		read = append(read, s.read(fleet)) // before the databases are held open: the files may take their time
	}
	right := map[string]bool{}
	s.f.WhileOpen(func(open []spec.HeldDatabase) {
		s.settle(ctx, open, read, right)
		s.f.mu.Lock()
		defer s.f.mu.Unlock()
		s.f.settled = right
	})
	return right[spec.MachineDatabaseName]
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
// and notes in right each database whose row is as the files say.
func (s *settler) settle(ctx context.Context, open []spec.HeldDatabase, read []spec.UpkeepSettings, right map[string]bool) {
	var rows spec.UpkeepSettingsRows
	for _, h := range open {
		if h.Fleet == "" {
			rows, _ = h.DB.(spec.UpkeepSettingsRows) //nolint:errcheck // one that keeps none is said below
		}
	}
	if rows == nil {
		s.failed(spec.MachineDatabaseName, errors.New("no machine's database that keeps them is open"))
		return
	}
	held, err := rows.UpkeepSettings(ctx)
	s.failed(spec.MachineDatabaseName, err)
	if err != nil {
		return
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
		right[r.Database] = err == nil
	}
}

// failed says once, until it changes, why the settings of database are not
// written; nil is that they are.
func (s *settler) failed(database string, err error) {
	s.told.failed("the upkeep settings of "+database+" are not written, so it is not kept in shape", err)
}

// checked are the databases held whose settings row the last round left
// right, and none while the machine's own is not, or its database was
// restored since: the rows are read there. A fleet taken on since that round
// waits for the next, so none is swept under a row the files no longer say.
// With anyFleet each fleet's is among them whatever its row, for the backup,
// which reads the machine's row alone.
type checked struct {
	f        *Fleets
	anyFleet bool
}

func (c checked) right(all []spec.HeldDatabase) []spec.HeldDatabase {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	if !c.f.settled[spec.MachineDatabaseName] {
		return nil
	}
	return slices.DeleteFunc(all, func(h spec.HeldDatabase) bool { return !c.anyFleet && !c.f.settled[h.Name] })
}

// Held is spec.HeldDatabases'.
func (c checked) Held() []spec.HeldDatabase { return c.right(c.f.Held()) }

// WhileOpen is spec.HeldDatabases'.
func (c checked) WhileOpen(do func([]spec.HeldDatabase)) {
	c.f.WhileOpen(func(all []spec.HeldDatabase) { do(c.right(all)) })
}
