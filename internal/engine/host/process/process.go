// Package process is skein-engine's life: it takes the user's one engine
// lock, opens the machine's database, owns again the fleets its list names,
// opens the engine's door, records where it listens, runs a worker for each
// fleet it owns, follows the list at each of the workers' readings, owning
// a fleet put on it and letting go one taken off, answers until it is told
// to stop, and stops cleanly, every worker ended, the socket removed and
// every database closed. Each fleet it owns has its database open and a
// worker of its own, so a fault in one fleet's worker ends no other.
package process

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Config is what the program hands in.
type Config struct {
	// Lock is the user's one engine lock, LockName in skein's state folder,
	// taken before anything opens; "" takes none, and then a socket a
	// killed engine left is refused and not replaced.
	Lock string
	// Folder is the socket's folder, absolute: door.Dir of skein's sockets
	// folder.
	Folder string
	// Record, when not nil, writes the socket's path where clients read it
	// (door.Record); one that fails closes the door, and the engine does
	// not start, since no client could find it.
	Record func(addr string) error
	// Listening, when not nil, is told the socket's path once it answers.
	Listening func(addr string)
	// Now is the clock a fleet is owned from; time.Now when nil.
	Now func() time.Time
	// Databases opens the machine's database and each owned fleet's; nil
	// opens none.
	Databases Databases
	// List keeps the fleets owned, so a new process owns them again: Own
	// puts a fleet on it and LetGo takes it off. nil keeps them in the
	// machine's database where Databases opens one (list.go), else none.
	List spec.FleetList
	// Processes reads the memory of the Engine and of each process it
	// started, for the engine-run answer; nil reads none (footprint.go).
	Processes func() []spec.EngineProcess
	// OwnCPU reads the Engine process's own CPU time, user and system, for
	// the engine-run answer's cost; nil leaves it unread (cost.go).
	OwnCPU func() (time.Duration, error)
	// Traces reads what the engine leaves in Folder, for the read of its log;
	// nil reads none.
	Traces spec.EngineTraces
	// Stream makes the stream of the owned fleets' commits, projects naming
	// the fleets owned now; with none, they are told to nobody.
	Stream func(projects func() []string) spec.CommitStream
	// Workers is how each owned fleet's worker runs: its loop, environment,
	// log and pauses. Its Fleets is the engine's own, the fleets it owns. No
	// Loop runs no worker.
	Workers spec.Workers
	// Tick is how often the engine reads again what it reads by the clock: a
	// minute when 0.
	Tick time.Duration
	// Upkeep, when not nil, asks skein-database for a copy, a restore or an
	// export of a database, and tells it whose upkeep settings are right.
	Upkeep Upkeep
	// Moves, when not nil, hands do each move of skein-database's stream until
	// ctx ends, one at a time, and one of Table "" for each of projects and the
	// machine's "" as the stream opens; an error is a stream that can't be read.
	Moves func(ctx context.Context, projects func() []string, do func(spec.Moved)) error
	// Sweep, when not nil, is a fleet's rule for its detail, or the machine's
	// for "", and Schedule the standing backup, as the settings files say
	// them, read again each Tick and written into the machine's database,
	// where skein-database's upkeep reads them (settings.go). By Sweep the long notes' files
	// of Notes no note needs any more are removed too (sweep.go). A nil Sweep
	// writes no settings and removes none.
	Sweep    func(fleet string) (spec.SweepRule, error)
	Schedule func() (spec.BackupSchedule, error)
	// IdleClose is how long a fleet's database goes unused before it is
	// closed, checked each Tick; the fleet stays owned and its next call
	// opens it again (idle.go). 0 closes none.
	IdleClose time.Duration
	// Weigh, when not nil, weighs an owned fleet's agents' scratch and tmp
	// and keeps it for status (weigh.go); nil weighs nothing.
	Weigh func(ctx context.Context, fleet string) error
	Notes spec.NoteBodies
	// JobHistoryKeep, when not nil, is how long skein job's runs are kept,
	// read at each run written, so a change takes no restart; nil keeps
	// every run.
	JobHistoryKeep func() time.Duration
	// Probes, when not nil, is a fleet's [[probe]]s, read again at least
	// once a minute: each is run by ProbeRun once every Every, and its agent
	// told when it fails, ProbeLine writing the ledger's line (probe.go).
	// Wake, when not nil, wakes agent of the owned fleet f for the note held
	// for it, inside the guards on a start.
	Wake func(ctx context.Context, f spec.EngineFleet, agent string) error
	// It needs what the Host's delivery needs.
	Probes    func(fleet string) ([]spec.Probe, error)
	ProbeRun  spec.ProbeRun
	ProbeLine ProbeLine
	// HookPort, when not nil, opens the http hook's port as soon as the
	// lock is held, so a call made while the Engine opens waits for it, and
	// gives what serves it: its questions answered by d until ctx ends,
	// returning once it is closed. A port opened and never served closes
	// with the ctx it was opened under. It says what went wrong itself: a
	// port that can't be opened stops no Engine, and the sessions that ask
	// at it are refused (R9).
	HookPort func(ctx context.Context) (serve func(ctx context.Context, d door.Decider))
	// HandRows, when not nil, is given the way to the fleets' rows once the
	// databases can be opened, before the Engine listens and its workers
	// start, so the program's own code, a loop inside it too, records
	// without a request to its own door.
	HandRows func(rows func(ctx context.Context, fleet string, write bool) (door.Rows, error))
	// HandTakeIn, when not nil, is given the take-in of a fleet's unsent
	// events with HandRows, so a read in the program's own code comes after
	// them as one at the door does.
	HandTakeIn func(takeIn func(ctx context.Context, fleet string))
	// HandOwned, when not nil, is given the way to the rows of the fleets
	// owned, with HandRows, for what the door serves of those alone.
	HandOwned func(rows func(ctx context.Context, fleet string) (door.Rows, error))
	// HandMachine, when not nil, is given what the machine's database keeps,
	// with HandRows, so the program's own code reaches it without a request
	// to its own door.
	HandMachine func(Machine)
	// HandInside, when not nil, is given what the door holds in memory once it
	// is open, so the program's own code reaches it without a request to its
	// own socket.
	HandInside func(*door.Inside)
	// Decide answers a hook's question; nil answers none, so each hook
	// refuses its tool call.
	Decide Decide
	// Down writes each owned fleet's line for the time the engine was down,
	// as it starts again; nil writes none.
	Down DownLine
	// Registered is whether this machine has set the fleet up, which has a
	// database made for it on its first question; nil has none registered.
	Registered func(fleet string) (bool, error)
	// Say, when not nil, is told each fleet the list names that could not
	// be owned, each one owned or let go as the list changes, a list that
	// can't be read, each scheduled backup that failed, and what the Host's
	// clock fires.
	Say func(format string, a ...any)
	// Machine, State and Inbox are the Host's: this machine's name, which a
	// decision's record gives too, skein's state folder, and the agents'
	// inboxes over a fleet's inbox table, nil where its database keeps
	// none. With all three and
	// Databases set, the Host's clock fires the owned fleets' timers
	// (clock.go), each kind by its handler in Timers, a delivery retry by
	// the Host's delivery where Timers has none.
	Machine string
	State   string
	Inbox   func(held spec.InboxRows) spec.Inbox
	Timers  map[string]TimerHandler
	// TakeIn, when not nil, gives put each event whose row was not written
	// where it happened, with the content its row names, and forgets the
	// ones put takes (unsent.go).
	TakeIn func(put func(spec.SpoolEvent, []byte) error) error
	// UnsentMoved, when not nil, has the folders unsent events are kept in
	// watched, each of fleets' made where it is not there, and is told once
	// one of them moved. It is called again before each look, so a folder
	// new since is watched too; nil from it is no notice (unsent.go).
	UnsentMoved func(fleets []string) <-chan struct{}
	// Waiting, when not nil, says how many unsent events wait and when the
	// oldest was kept, for the line that says a delay is a delay
	// (unsent.go).
	Waiting func() (int, time.Time, error)
	// KeepUnsent keeps an event recorded in answering a guard's question
	// whose write with its decision failed, for TakeIn (decide.go). With nil
	// each such event is written on its own, before the decision.
	KeepUnsent func(spec.EventPut) error
	// TakeInFleet, when not nil, is TakeIn of one fleet's events alone,
	// which a hook's question has taken in before it is answered: a
	// session's start, kept unsent since it never asks the Engine, binds its
	// agent before the session's first prompt is counted (decide.go).
	TakeInFleet func(fleet string, put func(spec.SpoolEvent, []byte) error) error
	// Leads, when not nil, is the agents the roster at file has report to a
	// person, each told once that its fleet is not kept, and Lines, when not
	// nil, the run-log lines held too long, each told once to its writer
	// (toldonce.go). Both need Alive and what the Host's delivery needs.
	Leads func(file string) ([]string, error)
	Lines spec.HeldLines
	// Exits, when not nil, begins the system's notice of processes ending,
	// until ctx ends, by which the end of a session's process is kept in its
	// agent's state at once (exits.go); nil leaves it to the round.
	Exits func(ctx context.Context) (spec.ExitWatch, error)
	// StartedBy is who started this run, spec.EngineStartedByService or
	// ByHand; by hand when "". Each run is kept in the machine's database
	// (runs.go) under Machine.
	StartedBy string
	// RestAfter, when not nil, is how long the engine goes with nothing
	// needing it before it ends its own run, read again at each ask; nil,
	// or a run its login unit started, never ends itself (rest.go). Rested
	// is each owned fleet's ledger line for that stop, Alive reads the
	// process table for the sessions that need it, and Jobs is a skein job
	// that runs on this machine, "" for none.
	RestAfter func() time.Duration
	// Answers, when not nil, is whether the engine that holds the lock takes
	// calls: one that does not is stopping, and its lock is waited for.
	Answers func(ctx context.Context) bool
	Rested  RestedLine
	// Stopped, when not nil, keeps how this run ended where a client reads
	// it with the engine down, told at the start with no reason.
	Stopped func(spec.EngineStop) error
	// LastStop, when not nil, is how the run before this one ended, read as
	// this one starts, and Build this program's build: after a stop of that
	// run's own, by the same build, no fleet is read until something moves
	// (spec.Workers.RestedAt).
	LastStop func() (spec.EngineStop, bool, error)
	Build    string
	// LastRound, when not nil, is the last round of a fleet's loop.
	LastRound func(fleet string) (spec.EngineRound, bool)

	// OwnCall is whether a call at the door, by its headers, is this
	// process's own, which keeps no engine up; nil is for none.
	OwnCall func(http.Header) bool
	Alive   spec.Liveness
	Jobs    func() (string, error)
	// Slots reads the machine's job slots, whose holders and waiters are
	// kept as rows of its database under Machine (slots.go); no Read keeps
	// none.
	Slots JobSlots
	// Accounts reads the account switcher, whose windows are kept as rows of
	// the database under Machine (accountwindows.go); no Read keeps none.
	Accounts SwitcherReads
	// CloseLimit is how long the stop gives the databases' closes together,
	// closeLimit when zero, and Abandon, when not nil, ends the process
	// where they have not returned by then (endlimit.go).
	CloseLimit time.Duration
	// EndLimit is how long the whole end has, spec.EngineEndLimit when zero.
	// Past it Abandon ends the process, every goroutine's stack in Log
	// first (endwhole.go). It is told whether the end was asked for
	// (spec.AskedStop).
	EndLimit time.Duration
	Log      io.Writer
	Abandon  func(asked bool)
}

// Run takes the lock at c.Lock, opens the machine's database, owns each
// fleet c.List names, opens the door in c.Folder, runs a worker for each
// fleet owned, and answers on the door until ctx ends; then
// it ends every worker, closes the door, each owned fleet's
// database and the machine's, and lets the lock go, all within c.EndLimit
// (endwhole.go). It returns nil after a
// clean stop, ErrRunning when another engine holds the lock, before
// anything opens, and the refusal when the workers can't run,
// the machine's database or the list can't be read, or the door could not
// open, before it listens.
func Run(ctx context.Context, c Config) (err error) {
	if err := runnable(c); err != nil {
		return err
	}
	if c.Lock != "" {
		held, herr := holdOnceFree(ctx, c.Lock, c.Answers)
		if herr != nil {
			return herr
		}
		defer func() { err = errors.Join(err, held.Release()) }()
	}
	serveHooks := func(context.Context, door.Decider) {}
	if c.HookPort != nil {
		pctx, closePort := context.WithCancel(ctx)
		defer closePort()
		serveHooks = c.HookPort(pctx)
	}
	now := c.Now
	if now == nil {
		now = time.Now
	}
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil) // after its stop is recorded, which reads the cause
	left, told, over := &awaited{}, make(chan error, 1), make(chan struct{})
	defer close(over) // once all that follows has ended
	defer func() { err = left.failsAsAsked(ctx, err) }()
	go left.limited(ctx, c, told, over)
	fl := NewFleets(now)
	if c.Stream != nil {
		fl.stream = c.Stream(fl.ownedNames)
	}
	fl.traces = c.Traces
	fl.procs, fl.ownCPU = c.Processes, c.OwnCPU
	fl.decide, fl.host, fl.say, fl.registered, fl.jobKeep = c.Decide, c.Machine, c.Say, c.Registered, c.JobHistoryKeep
	fl.takeFleet, fl.keepUnsent = c.TakeInFleet, c.KeepUnsent
	closeDatabases, err := openDatabases(ctx, c, fl)
	if err != nil {
		return err
	}
	reached := make(chan struct{})
	go leaveHeld(ctx, c, fl, closeDatabases, func(what string) bool { return left.cuts(nil, what) }, reached)
	defer func() {
		defer left.begins("the databases' close")()
		close(reached) // endCloses has its own limit
		ended := err
		err = errors.Join(err, endCloses(c, fl, closeDatabases, func(what string) bool { return left.cuts(ended, what) }))
	}()
	handOver(c, fl)
	seen, stopped, leaves := fl.recordsRun(ctx, c, now)
	left.leavesBy(leaves)
	defer func() { // before the databases close
		defer left.begins("the record of its stop")()
		stopped(err)
	}()
	if err := ownListed(ctx, c, fl); err != nil {
		return err
	}
	fl.saysDown(ctx, c, now(), said(c.Say)) // gap.go: before the clock writes
	cctx, endClock := context.WithCancel(ctx)
	clocked := make(chan struct{})
	startClock(cctx, c, fl, now, clocked)
	defer func() { // before the databases close
		defer left.begins("the clock")()
		endClock()
		<-clocked
	}()
	var opts []door.Option
	if c.Lock != "" { // held since Run began, so a killed engine's socket is this one's to replace
		opts = append(opts, door.Alone())
	}
	d, err := door.Open(ctx, c.Folder, keeper(c, fl, now), opts...)
	if err != nil {
		return err
	}
	if c.HandInside != nil {
		c.HandInside(d.Inside())
	}
	if c.Record != nil {
		if err := c.Record(d.Addr()); err != nil {
			return errors.Join(err, d.Close())
		}
	}
	defer beating(seen)() // beat.go
	if c.Listening != nil {
		c.Listening(d.Addr())
	}
	wctx, endWorkers := context.WithCancel(ctx)
	defer endWorkers()
	fl.tellsKept(d.Kept)
	ended := make(chan error, 1)
	loops := runWorkers(wctx, c, fl, d) // here, before the door and the jobs below read what it sets in fl
	left.beside("the fleets' loops", func() { ended <- <-loops })
	if c.Moves != nil {
		left.beside("the reading of the databases' stream", func() { fl.hearing(wctx, c) }) // heard.go
	}
	if c.Upkeep != nil {
		left.beside("the upkeep settings", func() { fl.settling(wctx, c, now) }) // settings.go
	}
	left.beside("the removal of old notes' files", func() { fl.sweepingNotes(wctx, c, now) }) // sweep.go
	left.beside("the probes", func() { fl.probing(wctx, c, now) })                            // probe.go
	left.beside("the close of unused databases", func() { fl.idling(wctx, c, now) })          // idle.go
	left.beside("the weighing of the agents' folders", func() { fl.weighing(wctx, c) })       // weigh.go
	left.beside("the take-in of unsent events", func() { fl.takeIn(wctx, c) })                // unsent.go
	left.beside("the job slots' rows", func() { fl.keepsSlots(wctx, c, now) })                // slots.go
	left.beside("the accounts' rows", func() { fl.keepsAccounts(wctx, c, now) })              // accountwindows.go
	if c.Workers.Loop != nil {
		fl.lastRound = c.LastRound
	}
	left.beside("the notices told once", func() { fl.tellingOnce(wctx, c, now) })                            // toldonce.go
	left.beside("the check of what needs the engine", func() { fl.restsWhenUnneeded(wctx, c, now, d, end) }) // rest.go
	left.beside("the wait for processes' ends", func() { fl.watchExits(wctx, c, now) })                      // exits.go
	left.beside("the hooks' port", func() { serveHooks(wctx, fl) })
	go func() { <-ctx.Done(); fl.stream.Stop() }() // a reader's stream ends as the door closes, never holding it open
	// a person's stop ends the run as a signal does, its workers with it: the
	// door would wait out each worker's open call before they were told
	d.Taken(func() { end(errStopTaken) })
	d.Own(c.OwnCall)
	closed := left.begins("the door")
	err = d.Serve(ctx)
	told <- err
	closed()
	fl.stream.Stop()
	endWorkers()
	left.wait()
	return errors.Join(err, <-ended)
}

// errStopTaken is the cause of a run a person's stop ended.
var errStopTaken = errors.New("a person's stop was taken")

// runnable refuses c's fleets' workers where they can't run: a pause of zero.
func runnable(c Config) error {
	if p := c.Workers; p.Loop != nil && (p.Every <= 0 || p.Again <= 0) {
		return fmt.Errorf("a fleet's loop can't run with its list read every %s and again after %s: each pause is more than zero", p.Every, p.Again)
	}
	return nil
}

// beside runs w's workers until ctx ends, and is told how they ended:
// at once, with nothing, where w runs none.
func beside(ctx context.Context, w spec.Workers) <-chan error {
	ended := make(chan error, 1)
	if w.Loop == nil {
		ended <- nil
		return ended
	}
	go func() { ended <- worker.Run(ctx, w) }()
	return ended
}

// openDatabases opens the machine's database through c.Databases and hands
// it to fl, which opens each fleet's as it owns it; the close it returns
// closes every fleet's database and the machine's, side by side, as Run's
// stop does, once however often it is asked. No Databases is none to open or close.
func openDatabases(ctx context.Context, c Config, fl *Fleets) (func() error, error) {
	if c.Databases == nil {
		return func() error { return nil }, nil
	}
	m, err := c.Databases.Machine(ctx)
	if err != nil {
		return nil, fmt.Errorf("the machine's database can't be opened, so the engine does not start: %w", err)
	}
	fl.sends = m
	fl.machine = m
	fl.tellsReplaced("", m)
	fl.upkeep = c.Upkeep
	fl.Opens(ctx, c.Databases)
	fl.copyWait = cmp.Or(c.CloseLimit, closeLimit) / 4
	return sync.OnceValue(fl.closeAll), nil
}

// ownListed owns again each fleet its list names (listOf), as a new
// process does, and has fl keep the list as fleets are owned and let go.
// No list is nothing to own.
func ownListed(ctx context.Context, c Config, fl *Fleets) error {
	list := listOf(c, fl)
	if list == nil {
		return nil
	}
	listed, err := list.Read(ctx)
	if err != nil {
		return fmt.Errorf("the list of fleets this engine owns can't be read, so the engine does not start: %w", err)
	}
	fl.keep = func(f spec.Fleet) error { _, err := list.Hand(ctx, f); return err }
	fl.drop = func(name string) error { _, err := list.Take(ctx, name); return err }
	fl.restore(listed, c.Say)
	return nil
}

// loopsTold is told each start and each end of a fleet's worker, as the door is.
type loopsTold interface {
	Began(fleet string)
	Ended(fleet, why string)
}

// runWorkers runs c's worker over fl's fleets until ctx ends, following
// the list as it changes where c has one, and tells d each worker's start and
// end by its fleet; the channel gets its end, nil
// at once where c runs no worker.
func runWorkers(ctx context.Context, c Config, fl *Fleets, d loopsTold) <-chan error {
	w := c.Workers
	if w.Keeping == nil {
		w.Keeping = &spec.KeepingBook{} // a hand-over reads which worker is held (own)
	}
	fl.keeping = w.Keeping
	w.Began = func(f spec.Fleet) { d.Began(f.Name) }
	w.Ended = func(f spec.Fleet, why string) { d.Ended(f.Name, why) }
	w.Ending = fl.leavesEnding
	w.Fleets, w.Moved, w.RestedAt = fl.Workers, fl.listed, fl.restedAt
	if list := listOf(c, fl); list != nil {
		read := func() ([]spec.Fleet, error) { return list.Read(ctx) }
		w.Fleets = func() ([]spec.Fleet, error) { fl.follow(read, said(c.Say)); return fl.Workers() }
	}
	return beside(ctx, w)
}

// said is say, or one that says nothing where say is nil.
func said(say func(format string, a ...any)) func(format string, a ...any) {
	if say == nil {
		return func(string, ...any) {}
	}
	return say
}

// handOver gives c's program the ways to what fl keeps, each that asks.
func handOver(c Config, fl *Fleets) {
	if c.HandRows != nil {
		c.HandRows(fl.Ledger)
	}
	if c.HandTakeIn != nil {
		c.HandTakeIn(fl.TakeIn)
	}
	if c.HandOwned != nil {
		c.HandOwned(fl.Rows)
	}
	if c.HandMachine != nil {
		c.HandMachine(fl)
	}
}
