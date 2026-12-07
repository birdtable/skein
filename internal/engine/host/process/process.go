// Package process is skein-engine's life: it opens the engine's door, says
// where it listens, answers until it is told to stop, and stops cleanly,
// the socket removed. Fleets, the fleets it owns, are held in memory, so a
// new process owns none.
package process

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// Config is what the program hands in.
type Config struct {
	// Folder is the socket's folder, absolute: door.Dir of the state folder.
	Folder string
	// Listening, when not nil, is told the socket's path once it answers.
	Listening func(addr string)
	// Now is the clock a fleet is owned from; time.Now when nil.
	Now func() time.Time
}

// Run opens the door in c.Folder and answers on it until ctx ends, then
// closes it. It returns nil after a clean stop, and the door's refusal when
// it could not open.
func Run(ctx context.Context, c Config) error {
	now := c.Now
	if now == nil {
		now = time.Now
	}
	d, err := door.Open(ctx, c.Folder, NewFleets(now))
	if err != nil {
		return err
	}
	if c.Listening != nil {
		c.Listening(d.Addr())
	}
	return d.Serve(ctx)
}
