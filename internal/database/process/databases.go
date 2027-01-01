package process

import (
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNoDatabase is an open of a database nobody made: it is not broken.
var ErrNoDatabase = errors.New("no such database")

// errEnding is an open asked for while the process ends.
var errEnding = errors.New("skein-database is ending: ask again")

// An Opener opens the database name, "machine" or "fleet-<name>".
type Opener interface {
	Open(ctx context.Context, name string) (io.Closer, error)
}

// A Maker is an Opener that also makes a fleet's database where there is none.
type Maker interface {
	Make(ctx context.Context, name string) (io.Closer, error)
}

// databases are those asked for so far. Each opens once, however many ask at
// once, on the process's own context, so an asker that gives up ends no open;
// one that did not open is opened again at the next ask.
type databases struct {
	ctx    context.Context //nolint:containedctx // the opens outlive the calls that ask for them
	opener Opener
	hold   func() (release func())                  // keeps the process while one opens
	moved  func(project string, moved []spec.Moved) // told each database's commits

	// replaced is told a database whose file a restore replaced, before
	// anyone is handed the new one.
	replaced func(name string)

	// unclosed is told a database whose close never returned: no process but
	// another may open its file.
	unclosed func(name string, err error)
	// say takes a line for the program's log.
	say func(format string, a ...any)

	mu     sync.Mutex
	ending bool
	all    map[string]*database
	gates  map[string]gate
	opens  sync.WaitGroup
	orders sync.WaitGroup
}

type database struct {
	opened chan struct{} // closed once the open under way has ended
	busy   bool
	db     io.Closer
	err    error // why the last open failed, kept while the next one runs
	shut   error // why its file is not open though it is, which its next use tries to mend
	used   time.Time
	idle   bool // closed as unused: it was open, so a reader reads it again
}

func newDatabases(ctx context.Context, o Opener, hold func() func(), moved func(string, []spec.Moved)) *databases {
	return &databases{ctx: ctx, opener: o, hold: hold, moved: moved, replaced: func(string) {}, unclosed: func(string, error) {}, say: func(string, ...any) {}, all: map[string]*database{}, gates: map[string]gate{}}
}

// An announcer is a database whose writer tells which tables each commit
// moved: the store's Writer.
type announcer interface {
	Announce(tell func(moved []spec.Moved))
}

// A fileTeller is a database that tells when its file is not open though it
// is, and when it is open again: the store's Writer.
type fileTeller interface {
	TellFile(tell func(err error))
}

// file is what next, name's database, tells of its file. It waits for
// nothing: a request is held until it is back.
func (d *databases) file(name string, next *database) func(err error) {
	return func(err error) {
		d.mu.Lock()
		next.shut = err
		d.mu.Unlock()
		switch {
		case err == nil:
			d.say("%s's database is open again", name)
		case errors.Is(err, spec.ErrNotClosed):
			d.unclosed(name, err)
		default:
			d.say("%s: %v; its next request tries again", name, err)
		}
	}
}

// projectOf is the fleet the database name is, "" for the machine's.
func projectOf(name string) string {
	fleet, _ := strings.CutPrefix(name, "fleet-")
	if name == "machine" {
		return ""
	}
	return fleet
}

// projects is projectOf of each open database, in order.
func (d *databases) projects() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for name, one := range d.all {
		if one.db != nil || one.idle {
			out = append(out, projectOf(name))
		}
	}
	slices.Sort(out)
	return out
}

// open answers once name is open, or why it is not.
func (d *databases) open(ctx context.Context, name string) error {
	return d.openWith(ctx, name, d.opener.Open)
}

// make is open, name made first where there is none.
func (d *databases) make(ctx context.Context, name string) error {
	m, ok := d.opener.(Maker)
	if !ok {
		return ErrNoDatabase
	}
	for {
		err := d.openWith(ctx, name, m.Make)
		// An open under way that makes none was joined: it has ended.
		if !errors.Is(err, ErrNoDatabase) || ctx.Err() != nil {
			return err
		}
	}
}

func (d *databases) openWith(ctx context.Context, name string, how func(context.Context, string) (io.Closer, error)) error {
	one, err := d.opening(name, how)
	if err != nil {
		return err
	}
	select {
	case <-one.opened:
	case <-ctx.Done():
		return ctx.Err()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return one.err
}

// database is name, open.
func (d *databases) database(ctx context.Context, name string) (io.Closer, error) {
	if err := d.open(ctx, name); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if one := d.all[name]; one != nil && one.db != nil && !d.ending {
		return one.db, nil
	}
	return nil, errEnding
}

// order begins one order of upkeep, whose context also ends when the process
// does. The process closes no database until done.
func (d *databases) order(ctx context.Context) (_ context.Context, done func(), err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ending {
		return nil, nil, errEnding
	}
	d.orders.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	unhook := context.AfterFunc(d.ctx, cancel)
	return ctx, func() {
		unhook()
		cancel()
		d.orders.Done()
	}, nil
}

// opening is name's database, its open begun where it is not open and none
// is under way.
func (d *databases) opening(name string, how func(context.Context, string) (io.Closer, error)) (*database, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ending {
		return nil, errEnding
	}
	one := d.all[name]
	if one != nil && (one.busy || one.db != nil) {
		return one, nil
	}
	next := &database{opened: make(chan struct{}), busy: true}
	if one != nil {
		next.err = one.err
	}
	d.all[name] = next
	release := d.hold()
	d.opens.Go(func() {
		defer release()
		db, err := how(d.ctx, name)
		if a, ok := db.(announcer); ok && err == nil { // before any write is handed to it
			a.Announce(func(moved []spec.Moved) { d.moved(projectOf(name), moved) })
		}
		if f, ok := db.(fileTeller); ok && err == nil {
			f.TellFile(d.file(name, next))
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		next.busy, next.db, next.err, next.used = false, db, err, time.Now()
		if err != nil {
			next.db = nil
		}
		if errors.Is(err, ErrNoDatabase) {
			delete(d.all, name)
		}
		close(next.opened)
	})
	return next, nil
}

// broken are those whose last open failed, or whose file did not open again
// since, by name.
func (d *databases) broken() []spec.BrokenDatabase {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []spec.BrokenDatabase
	for name, one := range d.all {
		if err := cmp.Or(one.err, one.shut); err != nil {
			out = append(out, spec.BrokenDatabase{Name: name, Reason: err.Error()})
		}
	}
	slices.SortFunc(out, func(a, b spec.BrokenDatabase) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// close waits for the opens and the orders under way, whose contexts have
// ended, and closes each database, telling at which one it is at.
func (d *databases) close(at func(step string) error) error {
	d.mu.Lock()
	d.ending = true
	d.mu.Unlock()
	d.opens.Wait()
	d.orders.Wait()
	var errs []error
	for name, one := range d.all {
		if one.db != nil {
			errs = append(errs, at("closing "+name), one.db.Close())
		}
	}
	return errors.Join(errs...)
}
