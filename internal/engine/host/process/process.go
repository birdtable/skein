// Package process is skein-engine's life: it opens the machine's
// database, owns again the fleets its list names, opens the engine's door,
// says where it listens, runs a worker for each fleet it owns, answers
// until it is told to stop, and stops cleanly, every worker ended, the
// socket removed and every database closed. Each fleet it owns has its
// database open and a worker of its own, so a fault in one fleet's worker
// ends no other.
package process

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Config is what the program hands in.
type Config struct {
	// Folder is the socket's folder, absolute: door.Dir of the state folder.
	Folder string
	// Listening, when not nil, is told the socket's path once it answers.
	Listening func(addr string)
	// Now is the clock a fleet is owned from; time.Now when nil.
	Now func() time.Time
	// Databases opens the machine's database and each owned fleet's; nil
	// opens none.
	Databases Databases
	// List keeps the fleets owned, so a new process owns them again: Own
	// puts a fleet on it and LetGo takes it off. nil keeps none.
	List spec.FleetList
	// Workers is how each owned fleet's worker runs: its program, line,
	// environment, log and pauses. Its Fleets is the engine's own, the
	// fleets it owns. An empty Program runs no worker.
	Workers spec.Workers
	// Say, when not nil, is told each fleet the list names that could not
	// be owned again, and what the Host's clock fires.
	Say func(format string, a ...any)
	// Machine, State and Inbox are the Host's: this machine's name, skein's
	// state folder and the agents' inboxes in it. With all three and
	// Databases set, the Host's clock fires the owned fleets' timers
	// (clock.go), each kind by its handler in Timers, a delivery retry by
	// the Host's delivery where Timers has none.
	Machine string
	State   string
	Inbox   spec.Inbox
	Timers  map[string]TimerHandler
}

// Run opens the machine's database, owns each fleet c.List names, opens
// the door in c.Folder, runs a worker for each fleet owned, and answers on
// the door until ctx ends; then it ends every worker, closes the door, each
// owned fleet's database and the machine's. It returns nil after a clean
// stop, and the refusal when the workers can't run, the machine's database
// or the list can't be read, or the door could not open, before it listens.
func Run(ctx context.Context, c Config) (err error) {
	if w := c.Workers; w.Program != "" && (!filepath.IsAbs(w.Program) || w.Every <= 0 || w.Again <= 0) {
		return fmt.Errorf("a fleet's worker can't run as %q, read every %s and again after %s: the program is a full path and each pause more than zero", w.Program, w.Every, w.Again)
	}
	now := c.Now
	if now == nil {
		now = time.Now
	}
	fl := NewFleets(now)
	if c.Databases != nil {
		m, merr := c.Databases.Machine(ctx)
		if merr != nil {
			return fmt.Errorf("the machine's database can't be opened, so the engine does not start: %w", merr)
		}
		defer func() { err = errors.Join(err, m.Close()) }()
		fl.open = func(name string) (FleetDatabase, error) { return c.Databases.Fleet(ctx, name) }
		defer func() { err = errors.Join(err, fl.closeAll()) }()
	}
	if c.List != nil {
		listed, lerr := c.List.Read()
		if lerr != nil {
			return fmt.Errorf("the list of fleets this engine owns can't be read, so the engine does not start: %w", lerr)
		}
		fl.keep = func(f spec.Fleet) error { _, err := c.List.Hand(ctx, f); return err }
		fl.drop = func(name string) error { _, err := c.List.Take(ctx, name); return err }
		fl.restore(listed, c.Say)
	}
	cctx, endClock := context.WithCancel(ctx)
	clocked := make(chan struct{})
	startClock(cctx, c, fl, now, clocked)
	defer func() { endClock(); <-clocked }() // before the databases close
	d, err := door.Open(ctx, c.Folder, fl)
	if err != nil {
		return err
	}
	if c.Listening != nil {
		c.Listening(d.Addr())
	}
	wctx, endWorkers := context.WithCancel(ctx)
	defer endWorkers()
	ended := make(chan error, 1)
	if w := c.Workers; w.Program != "" {
		w.Fleets = fl.Workers
		go func() { ended <- worker.Run(wctx, w) }()
	} else {
		ended <- nil
	}
	err = d.Serve(ctx)
	endWorkers()
	return errors.Join(err, <-ended)
}
