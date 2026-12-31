package process

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Fleets are the fleets the engine owns: door's Keeper. Where open is set,
// each fleet owned has its database open, in dbs. Where keep and drop are
// set, the fleets owned are kept in a list a new process owns again (Run).
type Fleets struct {
	// keeping is where the workers say each fleet's keeping state, nil with none.
	keeping *spec.KeepingBook

	traces spec.EngineTraces // nil reads no log (log.go)

	asking atomic.Int64 // the hooks' questions being answered (decide.go)

	mu    sync.Mutex
	owned map[string]spec.EngineFleet
	env   map[string]map[string]string
	now   func() time.Time
	open  func(name string) (FleetDatabase, error)
	has   func(name string) (bool, error)
	dbs   map[string]FleetDatabase
	// memories is what is held of each open database that tells its commits.
	memories map[string]*memory
	// used is when each fleet's database was last handed to a caller, and
	// closing each fleet whose database a let-go is closing, closed when it
	// has (open.go).
	used map[string]time.Time
	// lastUse and usedBy are each fleet's last hand-out to a caller and its
	// asker, kept past an idle close, for `skein engine`.
	lastUse map[string]time.Time
	usedBy  map[string]string
	closing map[string]chan struct{}
	// ended is set as the engine closes its databases to stop: none opens
	// after (openOne).
	ended bool
	// restedAt is when the run before this one stopped by itself, zero
	// where it ended in another way (runs.go).
	restedAt time.Time
	// handed counts each fleet's hand-overs at the door while its worker was
	// held (spec.Fleet.Handed).
	handed map[string]int
	// leavesEnding leaves which workers a stop still waits for (runs.go).
	leavesEnding func(fleets []string, within time.Duration)
	ends         closings // the closes running now (endlimit.go)
	// copyWait is how long the stop's closes wait for copying (closeAll).
	copyWait time.Duration
	sends    spec.SendLog // the machine's database, under mu: a restore changes it
	// openMachine opens the machine's database again after a restore.
	openMachine func() (MachineDatabase, error)
	// decide answers a hook's question and host is the machine its record
	// names; both set before the door opens.
	decide Decide
	host   string
	// takeFleet is Config's TakeInFleet, set as decide is.
	takeFleet func(fleet string, put func(spec.SpoolEvent, []byte) error) error
	// soon is each fleet with a background take-in running (takeSoon), true
	// where one more pass is wanted.
	soonMu sync.Mutex
	soon   map[string]bool
	// registered is Config's Registered, and jobKeep its JobHistoryKeep,
	// set as decide is.
	registered func(fleet string) (bool, error)
	jobKeep    func() time.Duration
	// taken is told, without waiting, each time a fleet's database is
	// opened, so its agents' folders are weighed at once (weigh.go).
	taken chan struct{}
	// timed is told, without waiting, each time a fleet's timers may have
	// moved: one set or dropped, or its database opened (clock.go).
	timed chan struct{}
	// listed is told, without waiting, each time the fleets that have a
	// worker may have moved: one owned, let go or reached, its environment
	// changed, or the list's database restored (listMoved). behind is a
	// let-go left for once no database is being read whole (caughtUp).
	listed chan struct{}
	behind bool
	// fresh is told, without waiting, each time a fleet's database is
	// opened, so its unsent events' folder is watched (unsent.go).
	fresh chan struct{}
	// say, where set, is told what the engine logs of a fleet's database,
	// such as a transaction that held its writer long.
	say  func(format string, a ...any)
	keep func(spec.Fleet) error
	drop func(name string) error
	// unread is whether the list could not be read when last followed, so it
	// is said once, and refused each listed fleet that is not owned, and why.
	unread  bool
	refused map[string]unkept
	// reached is each fleet a Command gave a worker, by name, until it is
	// owned (Reach), and keptMoved, where set, is told each fleet owned or
	// let go, with mu held: it must not call back.
	reached   map[string]spec.Fleet
	keptMoved func(fleet string)

	// The machine's database, and what keeps it and each fleet's in shape;
	// copying is held, for reading, while a backup or an export reads a
	// database whole or a sweep deletes from one, and a let-go or the stop takes it, so no database
	// closes under either.
	machine io.Closer
	procs   func() []spec.EngineProcess
	ownCPU  func() (time.Duration, error) // nil reads no CPU time (cost.go)
	upkeep  Upkeep                        // nil keeps none of them: no backup, restore or export
	copying sync.RWMutex
	// settled is each database whose upkeep settings row the last round left
	// as the files say, by its name among the held ones (settings.go).
	settled map[string]bool
	// tidying is whether old notes' files are being removed now, and need
	// what the last ask of the rest found (rest.go).
	tidying atomic.Bool
	need    atomic.Pointer[need]
	// lastRound is a fleet's loop's last round, nil where the
	// engine runs no loop.
	lastRound func(fleet string) (spec.EngineRound, bool)

	// stream is the owned fleets' commits, as each one's writer announces
	// them (stream.go).
	stream spec.CommitStream
}

// NewFleets is a keeper that owns no fleet, now telling it the time a fleet
// is owned from.
func NewFleets(now func() time.Time) *Fleets {
	f := &Fleets{owned: map[string]spec.EngineFleet{}, env: map[string]map[string]string{}, now: now, dbs: map[string]FleetDatabase{}, memories: map[string]*memory{},
		used: map[string]time.Time{}, lastUse: map[string]time.Time{}, usedBy: map[string]string{}, closing: map[string]chan struct{}{}, refused: map[string]unkept{}, reached: map[string]spec.Fleet{}, handed: map[string]int{}}
	f.stream = noStream{}
	f.taken, f.timed, f.fresh, f.listed = make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	return f
}

// Reach gives the fleet name a worker for a Command from the roster file,
// where it has none: the worker every fleet has, started in env over the
// engine's own and listed until the engine stops or a fleet of that name is
// owned and let go. It makes no round while the fleet is not owned, and runs
// each Command from its own caller's roster and in its environment, so one
// worker serves every caller, whatever shell or folder each is in. A fleet
// owned with file has its worker, so nothing changes; one owned with another
// file is refused, as is a name or file Own refuses.
func (f *Fleets) Reach(name, file string, env map[string]string) error {
	if err := ownable(name, file); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if o, ok := f.owned[name]; ok {
		if o.File != file {
			return fmt.Errorf("%s is %w, %s", name, door.ErrHeld, o.File)
		}
		return nil
	}
	if _, ok := f.reached[name]; !ok {
		f.reached[name] = spec.Fleet{Name: name, File: file, Env: maps.Clone(env)}
		f.listMoved()
	}
	return nil
}

// tellsKept has tell told each fleet owned or let go from now on (moved).
func (f *Fleets) tellsKept(tell func(fleet string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keptMoved = tell
}

// listMoved wakes the workers' reading of the fleets, without waiting on it.
func (f *Fleets) listMoved() { tellNow(f.listed) }

// caughtUp wakes the workers' reading where it left a let-go for later, as
// what held the databases open ends; neither lock is held.
func (f *Fleets) caughtUp() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.behind {
		f.behind = false
		f.listMoved()
	}
}

// moved tells keptMoved, and the workers' reading, that name is owned now,
// or let go; f.mu is held.
func (f *Fleets) moved(name string) {
	f.listMoved()
	if f.keptMoved != nil {
		f.keptMoved(name)
	}
}

// Own owns the fleet fl, whose roster is fl.File: an absolute, clean path
// to a file that is there, its worker run in fl.Env over the engine's own.
// Owning a fleet owned with the same file and environment again changes
// nothing, but that its worker runs again where it is held; with the same file and another environment its worker takes the
// new one, kept on the list; with another file it is refused, and the fleet
// is left as it was. A fleet is owned with its database open, and put on
// the list a new process owns again: one whose database can't be opened,
// or that can't be put on the list, is refused, saying why, and is not
// owned.
func (f *Fleets) Own(fl spec.Fleet) ([]spec.EngineFleet, error) {
	return f.own(fl, true)
}

// own owns fl as Own does, putting it on the list when listing.
func (f *Fleets) own(fl spec.Fleet, listing bool) ([]spec.EngineFleet, error) {
	if err := ownable(fl.Name, fl.File); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	held, ok := f.owned[fl.Name]
	switch {
	case ok && held.File != fl.File:
		return nil, fmt.Errorf("%s is %w, %s: let it go first", fl.Name, door.ErrHeld, held.File)
	case !ok:
		if err := f.take(fl, listing); err != nil {
			return nil, err
		}
	case listing && !maps.Equal(f.env[fl.Name], fl.Env):
		if f.keep != nil {
			if err := f.keep(fl); err != nil {
				return nil, fmt.Errorf("%s's new environment can't be put on the list of fleets this engine owns, so its loop keeps the one it had: %w", fl.Name, err)
			}
		}
		f.env[fl.Name] = maps.Clone(fl.Env)
		f.listMoved()
	}
	if listing && ok && f.keeping.Held(fl.Name) { // one that runs has nothing to start, and a later hold is not lifted by it
		f.handed[fl.Name]++
		f.listMoved()
	}
	return f.list(), nil
}

// ownable is why the fleet name, its roster file, can't be owned: a name
// skein.toml does not allow, or a file that is not an absolute, clean path
// to a file that is there; nil when it can be.
func ownable(name, file string) error {
	if !paths.IsName(name) {
		return fmt.Errorf("%w: %q is not a name skein.toml allows a fleet", door.ErrInvalid, name)
	}
	if !filepath.IsAbs(file) || filepath.Clean(file) != file {
		return fmt.Errorf("%w: the roster file %q is not an absolute, clean path", door.ErrInvalid, file)
	}
	fi, err := os.Stat(file)
	if err != nil {
		return fmt.Errorf("%w: the roster file %s can't be read: %w", door.ErrInvalid, file, err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: the roster file %s is not a file", door.ErrInvalid, file)
	}
	return nil
}

// take owns fl, a fleet not owned: its database opened, and put on the
// list when listing; f.mu is held. A fleet whose database can't be opened,
// or that can't be put on the list, is not owned, and its database is
// closed again.
func (f *Fleets) take(fl spec.Fleet, listing bool) error {
	if f.open != nil { // its ledger's calls may have opened it
		if _, err := f.openOne(fl.Name); err != nil {
			return fmt.Errorf("%s's database can't be opened, so this engine does not own it: %w", fl.Name, err)
		}
	}
	if listing && f.keep != nil {
		if err := f.keep(fl); err != nil {
			if cerr := f.closeOne(fl.Name); cerr != nil {
				err = errors.Join(err, fmt.Errorf("and its database did not close: %w", cerr))
			}
			return fmt.Errorf("%s can't be put on the list of fleets this engine owns, so it does not own it: %w", fl.Name, err)
		}
	}
	f.owned[fl.Name] = spec.EngineFleet{Name: fl.Name, File: fl.File, Since: f.now().UTC()}
	f.env[fl.Name] = fl.Env
	delete(f.reached, fl.Name)
	delete(f.refused, fl.Name)
	f.moved(fl.Name)
	return nil
}

// restore owns each fleet listed, as a new process does with the list it
// was left; a fleet it can't own is told to say and stays on the list, for
// the next start to own.
func (f *Fleets) restore(listed []spec.Fleet, say func(format string, a ...any)) {
	for _, fl := range listed {
		_, err := f.own(fl, false)
		if err == nil {
			continue
		}
		f.mu.Lock()
		f.refused[fl.Name] = unkept{name: fl.Name, file: fl.File, why: err.Error()}
		f.mu.Unlock()
		if say != nil {
			say("%s is on the list of fleets this engine owns, and is not owned: %v", fl.Name, err)
		}
	}
}

// follow matches the fleets owned to the list read gives, under the lock
// Own and LetGo take, which write the list: a fleet listed and not owned is
// owned, with the environment it was listed with; one owned and off the
// list, or listed with another roster, is let go, its database closed; an
// owned one's environment is the list's. While a backup runs, which holds
// the databases open, a let-go is left to the reading its end wakes, never
// waited for: the workers' reading is this one. A list that can't be read changes
// nothing, and a listed fleet that can't be owned stays listed; each is
// told to say once, until it changes.
func (f *Fleets) follow(read func() ([]spec.Fleet, error), say func(format string, a ...any)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	listed, err := read()
	if err != nil {
		if !f.unread {
			say("the list of fleets this engine owns can't be read, so it owns what it owned: %v", err)
		}
		f.unread = true
		return
	}
	f.unread = false
	byName := map[string]spec.Fleet{}
	for _, l := range listed {
		byName[l.Name] = l
	}
	maps.DeleteFunc(f.refused, func(name string, _ unkept) bool { _, ok := byName[name]; return !ok })
	f.letGoUnlisted(byName, say)
	f.ownListed(listed, say)
}

// letGoUnlisted is follow's let-gos; f.mu is held.
func (f *Fleets) letGoUnlisted(byName map[string]spec.Fleet, say func(format string, a ...any)) {
	idle := f.copying.TryLock()
	if idle {
		defer f.copying.Unlock()
	}
	for name, o := range f.owned {
		if l, ok := byName[name]; ok && l.File == o.File {
			f.env[name] = l.Env
			continue
		}
		if !idle {
			f.behind = true
			continue
		}
		delete(f.owned, name)
		delete(f.env, name)
		f.moved(name)
		say("%s is off the list of fleets this engine owns, or listed anew, so it is let go", name)
		if err := f.closeOne(name); err != nil {
			say("%s is let go, and its database did not close: %v", name, err)
		}
	}
}

// ownListed is follow's owning of what is listed and not owned; f.mu is held.
func (f *Fleets) ownListed(listed []spec.Fleet, say func(format string, a ...any)) {
	for _, l := range listed {
		if _, ok := f.owned[l.Name]; ok {
			continue
		}
		err := ownable(l.Name, l.File)
		if err == nil {
			err = f.take(l, false)
		}
		switch {
		case err != nil && f.refused[l.Name].why != err.Error():
			f.refused[l.Name] = unkept{name: l.Name, file: l.File, why: err.Error()}
			say("%s is on the list of fleets this engine owns, and is not owned: %v", l.Name, err)
		case err == nil:
			say("%s is on the list of fleets this engine owns, so it owns it", l.Name)
		}
	}
}

// Workers is every fleet owned, as its worker runs it: by name, with its
// roster and the environment it was listed with, kept; then each fleet a
// Command gave a worker (Reach), not kept.
func (f *Fleets) Workers() ([]spec.Fleet, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]spec.Fleet, 0, len(f.owned)+len(f.reached))
	for _, o := range f.list() {
		out = append(out, spec.Fleet{Name: o.Name, File: o.File, Env: f.env[o.Name], Kept: true, Handed: f.handed[o.Name]})
	}
	for _, name := range slices.Sorted(maps.Keys(f.reached)) {
		out = append(out, f.reached[name])
	}
	return out, nil
}

// closeOne closes the database of name, if one is open, and is what its
// Close said; f.mu is held.
func (f *Fleets) closeOne(name string) error {
	db, ok := f.dbs[name]
	if !ok {
		return nil
	}
	delete(f.dbs, name)
	delete(f.used, name)
	unwire(db)
	return f.ends.close(name, db)
}

// LetGo lets the fleet name go, takes it off the list and closes its
// database. A fleet not owned is refused. A database that fails to close, or a
// list it can't be taken off, is said, and the fleet is let go all the same.
func (f *Fleets) LetGo(name string) ([]spec.EngineFleet, error) {
	defer f.caughtUp()
	f.copying.Lock()
	defer f.copying.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.owned[name]; !ok {
		return nil, fmt.Errorf("%q is %w by this engine", name, door.ErrNotOwned)
	}
	delete(f.owned, name)
	delete(f.env, name)
	f.moved(name)
	// The row goes first: shut lets f.mu go while the database closes, and
	// follow would own a fleet still listed again.
	var errs []error
	if f.drop != nil {
		if err := f.drop(name); err != nil {
			errs = append(errs, fmt.Errorf("%s is let go, and can't be taken off the list of fleets this engine owns: %w", name, err))
		}
	}
	if err := f.shut(name); err != nil {
		errs = append(errs, fmt.Errorf("%s is let go, and its database did not close: %w", name, err))
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return f.list(), nil
}

// Rows are the owned fleet name's rows, written through its database's one
// writer, opened again if it was closed. A name skein.toml does not allow is
// refused, and so is a fleet not owned, or owned by an engine that opens no
// database.
func (f *Fleets) Rows(ctx context.Context, name string) (door.Rows, error) {
	if !paths.IsName(name) {
		return nil, fmt.Errorf("%w: %q is not a name skein.toml allows a fleet", door.ErrInvalid, name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.owned[name]; !ok {
		return nil, fmt.Errorf("%q is %w by this engine, so its rows are not kept here", name, door.ErrNotOwned)
	}
	db, ok := f.dbs[name]
	if !ok {
		if f.open == nil {
			return nil, fmt.Errorf("%s is owned with no database open, so its rows can't be kept", name)
		}
		var err error
		if db, err = f.openOne(name); err != nil {
			return nil, fmt.Errorf("%s's database can't be opened again, so its rows can't be kept: %w", name, err)
		}
	}
	return f.handOut(ctx, name, db), nil
}

// Ledger is the database the fleet name's ledger and events are kept in, the
// fleet owned or not: the one open, or one opened by name and held until the engine
// stops or lets the fleet go, with no entry on the list and no worker. A
// read (write false) of a fleet that has no database is nil and no error,
// and makes none. A name skein.toml does not allow is refused.
func (f *Fleets) Ledger(ctx context.Context, name string, write bool) (door.Rows, error) {
	if !paths.IsName(name) {
		return nil, fmt.Errorf("%w: %q is not a name skein.toml allows a fleet", door.ErrInvalid, name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if db, ok := f.dbs[name]; ok {
		return f.handOut(ctx, name, db), nil
	}
	if f.open == nil || f.has == nil {
		return nil, fmt.Errorf("this engine opens no database, so %s's history is not kept", name)
	}
	if !write {
		has, err := f.has(name)
		if err != nil {
			return nil, fmt.Errorf("whether %s has a database can't be read: %w", name, err)
		}
		if !has {
			return nil, nil
		}
	}
	db, err := f.openOne(name)
	if err != nil {
		return nil, fmt.Errorf("%s's database can't be opened: %w", name, err)
	}
	return f.handOut(ctx, name, db), nil
}

// opened tells the loops that a fleet's database was opened: the weighing,
// so its agents' folders are weighed now, not at the next tick (weigh.go),
// the clock, so its timers are read (clock.go), and the take-in, so its
// unsent events' folder is watched (unsent.go).
func (f *Fleets) opened() {
	tellNow(f.taken)
	f.timersMoved()
	tellNow(f.fresh)
}

// tellNow wakes the loop that waits on ch, without waiting on it: a wake it
// has not taken yet stands for this one too.
func tellNow(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// Sends is the machine's count of sends, refused where the engine opened no
// database.
func (f *Fleets) Sends() (spec.SendLog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sends == nil {
		return nil, errors.New("this engine has no machine's database open, so no send is counted")
	}
	return f.sends, nil
}

// closeAll closes every database still open, the fleets' and the machine's,
// as the engine stops. What holds copying is waited for, but keeps no other
// database open meanwhile: past copyWait the rest are closed first, and what
// was opened again while waiting is closed after. None opens after that: an
// act that a fleet's loop inside this process was left with may still write,
// and no one would close what it opened.
func (f *Fleets) closeAll() error {
	if f.holdCopies(cmp.Or(f.copyWait, closeLimit/4)) {
		defer f.copying.Unlock()
		return f.closeLast()
	}
	err := f.closeOpen()
	f.copying.Lock()
	defer f.copying.Unlock()
	return errors.Join(err, f.closeLast())
}

// closeLast is closeOpen, with none to open again (openOne).
func (f *Fleets) closeLast() error {
	f.mu.Lock()
	f.ended = true
	f.mu.Unlock()
	return f.closeOpen()
}

// closeOpen closes the databases open now side by side, so one whose close
// never returns keeps no other open.
func (f *Fleets) closeOpen() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	failed := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		errs = append(errs, err)
	}
	for name, db := range f.dbs {
		delete(f.dbs, name)
		wg.Go(func() {
			if err := f.ends.close(name, db); err != nil {
				failed(fmt.Errorf("close %s's database: %w", name, err))
			}
		})
	}
	wg.Go(func() {
		if err := f.closeMachine(); err != nil {
			failed(err)
		}
	})
	wg.Wait()
	return errors.Join(errs...)
}

// holdCopies takes copying, for writing, where it comes free within wait,
// and says whether it did.
func (f *Fleets) holdCopies(wait time.Duration) bool {
	for by := time.Now().Add(wait); !f.copying.TryLock(); time.Sleep(time.Millisecond) {
		if time.Now().After(by) {
			return false
		}
	}
	return true
}

// Owned is every fleet owned, by name.
func (f *Fleets) Owned() []spec.EngineFleet {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.list()
}

// list is every fleet owned, by name; f.mu is held.
func (f *Fleets) list() []spec.EngineFleet {
	out := make([]spec.EngineFleet, 0, len(f.owned))
	for _, v := range f.owned {
		v.Env = maps.Clone(f.env[v.Name])
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b spec.EngineFleet) int { return strings.Compare(a.Name, b.Name) })
	return out
}
