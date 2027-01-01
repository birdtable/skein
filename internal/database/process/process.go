package process

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-socket/listen"

	"github.com/birdtable/skein/internal/database/socket"
	"github.com/birdtable/skein/internal/kernel/commitstream"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The steps of a start, in order, as Config's Step is told them and the
// lock's note says them.
const (
	StepLocked    = "holds the lock" // and has not said so in the note yet
	StepNoted     = "starting"
	StepListening = "listening"
	StepRecorded  = "recorded its socket"
	StepServing   = "serving"
	stepEnding    = "ending"
)

// Steps is every step of a start, in order.
func Steps() []string {
	return []string{StepLocked, StepNoted, StepListening, StepRecorded, StepServing}
}

// Config is what one skein-database runs with.
type Config struct {
	State     string // skein's state folder: the lock and the socket's record
	Sockets   string // the folder its socket goes in
	Start     string // when this process started, as the process table says it
	Build     string // its build, for its health
	Program   string // the file it runs from, for its health
	Databases Opener
	Machine   string // the machine's name, as a ledger line says it
	// Installed is whether process pid runs the installed skein-engine; with
	// none, nobody writes.
	Installed func(ctx context.Context, pid int) (bool, error)
	// Upkeep does the upkeep ordered of it; nil, every order is refused.
	Upkeep Upkeep
	// Keep does the upkeep on a schedule; nil, there is none.
	Keep Keep
	// Footprints reads what each database in held takes; nil, it is refused.
	Footprints func(ctx context.Context, held spec.HeldDatabases) []spec.EngineDatabase
	Waiting    func() (int, error) // how many files of events wait to be taken in
	Rest       time.Duration       // how long it stays after its last connection, spec.DatabaseRest where 0
	IdleClose  time.Duration       // how long a fleet's database stays open unused, idleClose where 0
	Step       func(step string)   // told each step of the start, once it is done
	// Say takes a line for the program's log; nil says nothing.
	Say func(format string, a ...any)
}

// An Upkeep does what one message of spec.DatabaseUpkeep orders for the
// database name, "machine" or "fleet-<name>", and answers it. db is that
// database; the context ends with the process.
type Upkeep func(ctx context.Context, name string, db spec.OrderedDatabase, m spec.DatabaseMessage) spec.DatabaseAnswer

const (
	grace      = 5 * time.Second // what a call open as it stops gets
	headerWait = 10 * time.Second
	// quietConnection is how long a connection with no call in it stays
	// open: longer than any client keeps one, since closing one here would
	// end the hold its client has on the process.
	quietConnection = 30 * 24 * time.Hour
	maxAsk          = 4 << 10
)

// Run holds the lock, listens and serves until ctx ends or its rest is over.
// It stops listening first, then closes each database, and lets the lock go
// last, so whoever waits for the lock finds every database closed. Another
// that holds the lock is ErrRunning.
//
// A database whose close never returned ends it too, with
// spec.ErrNotClosed: its file is safe to open in another process alone, once
// this one is gone. The lock then goes as the process does, and not before.
func Run(ctx context.Context, c Config) (err error) {
	h, err := hold(ctx, c.State, c.Start)
	if err != nil {
		return err
	}
	defer func() {
		if !errors.Is(err, spec.ErrNotClosed) {
			err = errors.Join(err, h.l.Release())
		}
	}()
	c.told(StepLocked)
	if err := h.at(StepNoted); err != nil {
		return err
	}
	c.told(StepNoted)
	l, err := listenLocal(ctx, c.Sockets)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closed(l.Close())) }()
	if err := h.at(StepListening); err != nil {
		return err
	}
	c.told(StepListening)
	if err := record(c.State, l.Addr().String()); err != nil {
		return err
	}
	if err := h.at(StepRecorded); err != nil {
		return err
	}
	c.told(StepRecorded)
	return c.serve(ctx, h, l)
}

// serve answers until ctx ends, the rest is over or a database's close never
// returned, then closes the databases.
func (c Config) serve(ctx context.Context, h *held, l *listen.Listener) error {
	rest := c.Rest
	if rest == 0 {
		rest = spec.DatabaseRest
	}
	idle := listen.NewIdle(rest, grace)
	eng := &engine{away: time.Now().UTC()} // away until its first granted write
	l.Listener = connections{Listener: l.Listener, hold: idle.Hold, engine: eng}
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	opens, stop := context.WithCancel(ctx)
	defer stop()
	var all *databases
	stream := commitstream.New(spec.DatabaseProgram, func() []string { return all.projects() })
	all = newDatabases(opens, c.Databases, idle.Hold, stream.Moved)
	all.say = c.say
	all.unclosed = func(name string, err error) {
		end(fmt.Errorf("%s ends, so that another can open %s's database: %w", spec.DatabaseTitle, name, err))
	}
	go func() { <-opens.Done(); stream.Stop() }() // a follower's stream ends as it stops, never holding it open
	if err := h.at(StepServing); err != nil {
		return err
	}
	c.told(StepServing)
	c.closingIdle(opens, all)
	keep := sync.OnceFunc(func() { c.keeping(opens, all, eng) })
	err := listen.Serve(ctx, []*listen.Listener{l}, listen.Same(eng.says(c.Waiting, c.answers(all, stream, eng, keep))),
		listen.Options{Idle: idle, Grace: grace, ReadHeaderTimeout: headerWait, KeepAlive: quietConnection, ConnContext: peerContext})
	stop()
	if why := context.Cause(ctx); errors.Is(why, spec.ErrNotClosed) {
		err = errors.Join(why, err)
	}
	return errors.Join(err, h.at(stepEnding), all.close(h.at))
}

func (c Config) told(step string) {
	if c.Step != nil {
		c.Step(step)
	}
}

// answers is what the socket serves. The health waits for no database. keep
// is called at each word that the machine's settings are right.
func (c Config) answers(all *databases, stream spec.EngineStream, eng *engine, keep func()) http.Handler {
	since := time.Now().UTC()
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+spec.DatabaseHealthPath, func(w http.ResponseWriter, _ *http.Request) {
		out := spec.DatabaseHealth{PID: os.Getpid(), Build: c.Build, Program: c.Program, Since: since, Broken: all.broken()}
		if away := eng.awaySince(); !away.IsZero() {
			out.EngineAwaySince = &away
		}
		n, err := c.Waiting()
		if out.Waiting = n; err != nil {
			out.Waiting, out.WaitingUnread = 0, err.Error()
		}
		answer(w, http.StatusOK, out)
	})
	open := func(w http.ResponseWriter, r *http.Request, name string) (any, bool) { return opened(all, w, r, name) }
	installed := c.Installed
	if installed == nil {
		installed = func(context.Context, int) (bool, error) { return false, nil }
	}
	say := c.Say
	if say == nil {
		say = func(string, ...any) {}
	}
	writers := &grants{state: c.State, machine: c.Machine, installed: installed, say: say, given: map[string]string{}}
	all.replaced = func(name string) {
		writers.forget(name)
		if name == spec.MachineDatabaseName {
			eng.unsettle()
		}
	}
	mux.HandleFunc("POST "+spec.DatabaseOpenPath, opens(all, writers))
	mux.Handle("POST "+spec.DatabaseQuestionPath, socket.Questions(c.asked(all)))
	mux.HandleFunc("GET "+spec.DatabaseFootprintsPath, c.footprints(all))
	mux.Handle("GET "+spec.DatabaseStreamPath, socket.Streams(stream))
	mux.Handle("POST "+spec.DatabaseAskPath+"{"+spec.DatabaseAskName+"}", socket.Asks(open))
	grant := func(ctx context.Context, name string, db any, pid int) error {
		err := writers.allow(ctx, name, db, pid)
		if err == nil {
			eng.wrote(ctx)
		}
		return err
	}
	mux.Handle("POST "+spec.DatabaseWritePath+"{"+spec.DatabaseAskName+"}", toWrite(socket.Writes(open, grant)))
	mux.Handle("POST "+spec.DatabaseSettledPath, toWrite(socket.Settled(open, grant, func(names []string) {
		if eng.settle(names) {
			keep()
		}
	})))
	mux.Handle("POST "+spec.DatabaseUpkeepPath+"{"+spec.DatabaseAskName+"}", socket.Orders(c.orders(all)))
	return letGo(mux)
}

// opens answers a DatabaseOpen once its database is open. One to be made is
// made for the writer alone.
func opens(all *databases, writers *grants) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var ask spec.DatabaseOpen
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAsk)).Decode(&ask); err != nil {
			refuse(w, http.StatusBadRequest, fmt.Errorf("this ask can't be read: %w", err))
			return
		}
		if ask.Make && named(ask.Database) == nil {
			pid, err := socket.WriterOf(r)
			if err == nil {
				_, err = writers.writer(r.Context(), pid)
			}
			if err != nil {
				refuse(w, http.StatusForbidden, err)
				return
			}
			if err = all.keep(r.Context(), ask.Database); err == nil {
				err = all.make(r.Context(), ask.Database)
			}
			if err != nil {
				refuse(w, http.StatusServiceUnavailable, err)
				return
			}
		}
		if _, ok := opened(all, w, r, ask.Database); ok {
			answer(w, http.StatusOK, ask)
		}
	}
}

// orders is c.Upkeep as the socket hands it an order, nil where there is none.
func (c Config) orders(all *databases) socket.Upkeep {
	if c.Upkeep == nil {
		return nil
	}
	return func(ctx context.Context, name string, m spec.DatabaseMessage) spec.DatabaseAnswer {
		if err := named(name); err != nil {
			return spec.DatabaseAnswer{Refused: spec.RefusalOf(err)}
		}
		ctx, done, err := all.order(ctx)
		if err != nil {
			return spec.DatabaseAnswer{Refused: spec.RefusalOf(err)}
		}
		defer done()
		db := &ordered{all: all, name: name, gate: all.gate(name)}
		defer db.done()
		return c.Upkeep(ctx, name, db, m)
	}
}

// footprints answers what each open database takes, none closed while it is
// read.
func (c Config) footprints(all *databases) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if c.Footprints == nil {
			refuse(w, http.StatusNotFound, errors.New("this skein-database reads no database's footprint"))
			return
		}
		ctx, done, err := all.order(r.Context())
		if err != nil {
			refuse(w, http.StatusServiceUnavailable, err)
			return
		}
		defer done()
		answer(w, http.StatusOK, spec.DatabaseFootprints{Databases: c.Footprints(ctx, allOpen{all})})
	}
}

// named refuses a name that is no database's.
func named(name string) error {
	if fleet, ok := strings.CutPrefix(name, "fleet-"); name != "machine" && (!ok || fleet == "") {
		return fmt.Errorf("%q names no database: machine, or fleet-<name>", name)
	}
	return nil
}

// opened is name's database, open until the request is answered. Where there
// is none to give, the request is refused with why.
func opened(all *databases, w http.ResponseWriter, r *http.Request, name string) (any, bool) {
	if err := named(name); err != nil {
		refuse(w, http.StatusBadRequest, err)
		return nil, false
	}
	db, err := all.use(r.Context(), name)
	switch {
	case errors.Is(err, ErrNoDatabase):
		refuse(w, http.StatusNotFound, err)
	case err != nil:
		refuse(w, http.StatusServiceUnavailable, err)
	default:
		return db, true
	}
	return nil, false
}

func refuse(w http.ResponseWriter, code int, err error) {
	answer(w, code, spec.DatabaseProgramRefusal{Kind: spec.RefusalOf(err).Kind, Error: err.Error()})
}

func answer(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) //nolint:errcheck // a caller that went away has no one left to tell
}
