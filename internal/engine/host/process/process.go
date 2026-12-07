// Package process is skein-engine's life: it takes the user's one engine
// lock, opens the machine's database, opens the engine's door, says where it listens, answers until
// it is told to stop, and stops cleanly, the socket removed and every
// database closed. Fleets, the fleets it owns, are held in memory, so a new
// process owns none, and each fleet it owns has its database open.
package process

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// Config is what the program hands in.
type Config struct {
	// Lock is the user's one engine lock, LockName in skein's state folder,
	// taken before anything opens; "" takes none.
	Lock string
	// Folder is the socket's folder, absolute: door.Dir of the state folder.
	Folder string
	// Listening, when not nil, is told the socket's path once it answers.
	Listening func(addr string)
	// Now is the clock a fleet is owned from; time.Now when nil.
	Now func() time.Time
	// Databases opens the machine's database and each owned fleet's; nil
	// opens none.
	Databases Databases
}

// Run takes the lock at c.Lock, opens the machine's database, then the
// door in c.Folder, and answers on it until ctx ends; then it closes the
// door, each owned fleet's database and the machine's, and lets the lock
// go. It returns nil after a clean stop, ErrRunning when another engine
// holds the lock, before anything opens, and the refusal when the
// machine's database or the door could not open, before it listens.
func Run(ctx context.Context, c Config) (err error) {
	if c.Lock != "" {
		held, herr := hold(c.Lock)
		if herr != nil {
			return herr
		}
		defer func() { err = errors.Join(err, held.Release()) }()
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
	d, err := door.Open(ctx, c.Folder, fl)
	if err != nil {
		return err
	}
	if c.Listening != nil {
		c.Listening(d.Addr())
	}
	return d.Serve(ctx)
}
