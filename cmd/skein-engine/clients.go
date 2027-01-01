package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/facts/refused"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// writesHeld is how many writes of one database wait for skein-database at
	// most; one more is refused.
	writesHeld = 1000
	// drainWait is how long a close waits for them, inside the limit of the
	// Engine's own stop, and drainLook how often it looks.
	drainWait = 3 * time.Second
	drainLook = 10 * time.Millisecond
)

// clients are the Engine's databases, each reached through skein-database,
// which alone opens their files. Its writes and its reads go over connections
// of their own, so no long read holds a write back; the one the writes were
// granted on stays open for as long as the Engine runs, which tells
// skein-database that the Engine is there.
type clients struct {
	ctx           context.Context //nolint:containedctx // the Engine's run: a queue outlives the call that opened its database
	dirs          paths.Dirs
	say           func(string, ...any)
	up            func(context.Context) error
	writes, reads *databaseclient.Program
	asks          askCounts

	mu   sync.Mutex
	open map[string]*database // by the database's name; one that closed with writes waiting stays
}

// newClients are the databases under d, up having the skein-database that
// takes this Engine's writes run: asked before a database is opened, and
// whenever a call has no answer or the one that answers takes no write of this
// Engine. end lets them go.
func newClients(ctx context.Context, d paths.Dirs, say func(string, ...any), up func(context.Context) error) (c *clients, end func()) {
	ctx, cancel := context.WithCancel(ctx)
	s := &supervisor{ctx: ctx, run: up}
	c = &clients{ctx: ctx, dirs: d, say: say, up: s.Up, writes: databaseclient.At(d.State), reads: databaseclient.At(d.State), open: map[string]*database{}}
	c.writes.Up, c.reads.Up = s.Up, s.Up
	return c, func() {
		spec.LetGoProjectRows(d.State) // the build's way again
		cancel()
		c.writes.Close()
		c.reads.Close()
	}
}

// Machine opens the machine's database, and holds its registry of projects as
// the one the Engine's own code reads for its state folder.
func (c *clients) Machine(ctx context.Context) (process.MachineDatabase, error) {
	db, err := c.opened(ctx, "")
	if err != nil {
		return nil, err
	}
	return holdsProjects(c.dirs.State, db), nil
}

// Fleet opens the fleet name's database, made where there is none.
func (c *clients) Fleet(ctx context.Context, name string) (process.FleetDatabase, error) {
	db, err := c.opened(ctx, name)
	if err != nil {
		return nil, err
	}
	return db.asFleet(), nil
}

// Has is whether the fleet name's database was made.
func (c *clients) Has(name string) (bool, error) { return databaseclient.Has(c.dirs, name) }

// opened has skein-database open fleet's database, the machine's for "", and
// is the client of it.
func (c *clients) opened(ctx context.Context, fleet string) (*database, error) {
	name := spec.DatabaseNameOf(fleet)
	if err := c.up(ctx); err != nil {
		return nil, err
	}
	if err := c.writes.Make(ctx, name); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if db, ok := c.open[name]; ok {
		return db, nil
	}
	db := c.database(name)
	c.open[name] = db
	return db, nil
}

// database is a new client of the database name over both connections.
func (c *clients) database(name string) *database {
	return newDatabase(c.ctx, wiring{name: name, state: c.dirs.State, say: c.say,
		write: c.writes.To(name), read: c.reads.To(name), letGo: func() { c.forget(name) },
		asked: func(message string) { c.asks.count(name, message) }})
}

// A wiring is what one database's client is made of: the ways its writes and
// its reads are sent, the state folder a refused write is kept under, what
// its close lets go of, and who is told of each message asked, nil for nobody.
type wiring struct {
	name, state string
	say         func(string, ...any)
	write, read databaseclient.Send
	letGo       func()
	asked       func(message string)
}

// newDatabase is a client of w's database, its writes through a queue that
// runs until its close, or ctx's end.
func newDatabase(ctx context.Context, w wiring) *database {
	db := &database{ctx: ctx, letGo: w.letGo}
	db.q = databaseclient.NewQueue(func(ctx context.Context, m spec.DatabaseMessage) (a spec.DatabaseAnswer, err error) {
		if !slices.Contains(spec.DatabaseWrites(), m.Name) {
			return w.read(ctx, m)
		}
		// Only a binding's: the facts and the events taken in are sent beside it.
		binding := m.Name == putBinding
		if binding {
			db.sending(m)
		}
		answered := false
		defer func() { // also where the send panics: the write may be stored
			if !answered {
				a = spec.DatabaseAnswer{}
				if binding {
					db.sending(spec.DatabaseMessage{}) // its row is not known to be stored
				}
			}
			db.tried(m.Name, a) // before the write's caller hears of it
		}()
		a, err = w.write(ctx, m)
		answered = err == nil
		return a, err
	}, writesHeld)
	db.q.Say = func(format string, args ...any) { w.say("%s: %s", w.name, fmt.Sprintf(format, args...)) }
	db.q.OnReplaced = db.wasReplaced
	db.q.OnRefused(func(s databaseclient.SetAside) {
		r := refused.Write{Database: w.name, Name: s.Message.Name, Why: s.Why, At: time.Now()}
		if err := refused.Keep(ctx, w.state, r); err != nil {
			w.say("%s refused a write, %s (%s), and it could not be kept to be shown: %v", w.name, r.Name, r.Why, err)
		}
	})
	send := db.q.Send
	if w.asked != nil {
		send = func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			w.asked(m.Name)
			return db.q.Send(ctx, m)
		}
	}
	db.run = rand.Text()
	db.Client = databaseclient.New(send, db.run)
	run, stop := context.WithCancel(ctx)
	db.stop = stop
	go db.q.Run(run)
	return db
}

func (c *clients) forget(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.open, name)
}

// A database is one database as the Engine uses it: what it asks and writes,
// and what it is told of its writes and of a restore.
type database struct {
	*databaseclient.Client
	ctx   context.Context //nolint:containedctx // the Engine's run, as clients has it: Jobs is asked with none
	q     *databaseclient.Queue
	stop  context.CancelFunc
	letGo func()
	run   string // what its writes' messages name this client by

	mu       sync.Mutex
	onWrite  func(write string, a spec.DatabaseAnswer)
	replaced func()
	fleet    *fleetDatabase // asFleet's, nil until asked for
	held     heldTables     // what is held of it, nil until it is a fleet's or the machine's
}

// sending has the held bindings keep what m, a PutBinding about to be sent,
// writes; the empty message leaves none kept.
func (d *database) sending(m spec.DatabaseMessage) {
	d.mu.Lock()
	f := d.fleet
	d.mu.Unlock()
	if f != nil {
		f.kept.bindings.sending(m)
	}
}

// holds has d drop held, what is held of it, as its writes and its life say.
func (d *database) holds(held heldTables, movedBy map[string][]string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.held = held
	d.onWrite = func(write string, a spec.DatabaseAnswer) { held.tried(movedBy, write, a) }
}

// dropHeld lets go of all that is held of d.
func (d *database) dropHeld() {
	d.mu.Lock()
	held := d.held
	d.mu.Unlock()
	held.dropAll()
}

// OnWrite has tell told the name of each write and its answer a after every try
// of it, before the write's caller is answered: also of one refused, and of one
// not answered, whose a is empty. That one may be stored all the same: its
// answer was lost, and sent again it is refused as there already.
func (d *database) OnWrite(tell func(write string, a spec.DatabaseAnswer)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.onWrite = tell
}

func (d *database) tried(write string, a spec.DatabaseAnswer) {
	d.mu.Lock()
	tell := d.onWrite
	d.mu.Unlock()
	if tell != nil {
		tell(write, a)
	}
}

// OnReplaced has tell let go of what was read of the database whenever a
// restore replaced it.
func (d *database) OnReplaced(tell func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.replaced = tell
}

// wasReplaced has what was read let go, and then goes on with the restored
// database: also where the Engine has it closed, and holds nothing of it.
func (d *database) wasReplaced() {
	d.mu.Lock()
	tell := d.replaced
	d.mu.Unlock()
	if tell != nil {
		tell()
	}
	d.Reopen()
}

// Reopen goes on with the restored database, everything held of the one before
// dropped first, so nothing read before a restore decides anything after it.
func (d *database) Reopen() {
	d.dropHeld()
	d.q.Reopen()
}

// shownWait is how long skein-database has to answer what is only shown.
const shownWait = 3 * time.Second

// Jobs is what skein-database's writer of it does, unread where it does not say.
func (d *database) Jobs() []spec.JobState {
	ctx, cancel := context.WithTimeout(d.ctx, shownWait)
	defer cancel()
	jobs, err := d.Client.Jobs(ctx)
	if err != nil {
		return []spec.JobState{{Name: "writer", Unread: err.Error()}}
	}
	return jobs
}

// Close waits for the writes skein-database has not answered. Where some are
// left the error counts them, and they are still sent for as long as the
// Engine runs. What is held of it goes first: a closed database is told of no
// move.
func (d *database) Close() error {
	d.dropHeld()
	for end := time.Now().Add(drainWait); d.q.Waiting() > 0; time.Sleep(drainLook) {
		if time.Now().After(end) {
			return fmt.Errorf("%d writes are not confirmed by skein-database", d.q.Waiting())
		}
	}
	d.letGo()
	d.stop()
	return nil
}
