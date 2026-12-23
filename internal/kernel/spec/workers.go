package spec

import (
	"context"
	"maps"
	"time"
)

// A Fleet is one project the Engine runs a worker for: its name, its
// skein.toml by its full path, and the environment its worker runs with,
// over the Engine's own: what the up that handed it over had, as a watch's
// own unit carried it before the Engine. Kept is a fleet the Engine owns.
// One it does not own has the same worker, from its first Command on, which
// runs each Command in the environment and from the roster of its caller, and
// makes rounds only from when the Engine keeps the fleet.
type Fleet struct {
	Name string
	File string
	Env  map[string]string
	Kept bool
	// RestedAt is when the Engine stopped by itself, nothing of any fleet's
	// alive, where this fleet's worker is its first since then: its first
	// round waits for something to move. Zero for every other worker.
	RestedAt time.Time
	// Handed counts the times the fleet was handed to this Engine while its
	// worker was held: one held after its ends runs again once it moves.
	Handed int
}

// Same is whether f and g are one fleet, as listed: name, file and
// environment.
func (f Fleet) Same(g Fleet) bool {
	return f.Name == g.Name && f.File == g.File && maps.Equal(f.Env, g.Env)
}

// A FleetList is the fleets the Engine was handed: up --apply --watch hands
// one over, down takes it back, and the Engine keeps it in the machine's
// database. A person's command reaches it through the Engine's door alone,
// so with the Engine down it is unread, never empty.
type FleetList interface {
	// Read is every fleet listed, by name.
	Read(ctx context.Context) ([]Fleet, error)
	// Hand lists f, or its new file and environment in place of the ones
	// listed, and is whether the list changed.
	Hand(ctx context.Context, f Fleet) (bool, error)
	// Take takes the fleet named name off, and is whether it was on.
	Take(ctx context.Context, name string) (bool, error)
}

// Workers is what the Engine runs its workers with: one per fleet Fleets
// lists, each a process of its own unless Inside is set, so a fault in one
// ends no other.
type Workers struct {
	// Program is the worker's program, by its full path, and Args what it
	// runs a fleet with. Env is a fleet's worker's whole environment.
	Program string
	Args    func(Fleet) []string
	Env     func(Fleet) []string
	// Inside, when not nil, is a fleet's worker in this process, run in
	// Program's place until its context ends, which carries the fleet's Env
	// and its roster's folder: a step (kernel/step), so a panic in it is how
	// that fleet's worker ended and no other's. nil runs Program.
	Inside func(ctx context.Context, f Fleet) error
	// Log, when not nil, is the file a run's stdout and stderr are appended
	// to, its folder made, opened for each run and closed after it.
	Log func(Fleet) (string, error)
	// Fleets is the list, read again each time Moved tells, and after Every
	// whatever was told, for a move that was not. A nil Moved tells nothing.
	Fleets func() ([]Fleet, error)
	Moved  <-chan struct{}
	Every  time.Duration
	// Again is how long a fleet's worker that ended waits before it runs
	// again while the fleet is listed, and Grace how long one being ended
	// has between the request to stop and the kill.
	Again, Grace time.Duration
	// Most and Window bound a worker that keeps ending: Again doubles for
	// each other end in Window, and one that ended Most times in it is
	// held, said once, until its fleet is handed over again. Most 0 is no bound.
	Most   int
	Window time.Duration
	// RestedAt is when the Engine's last run stopped by itself, where this
	// one follows it, zero else: the first worker of each kept fleet on the
	// first list is told it (Fleet.RestedAt), and none after.
	RestedAt time.Time
	// Say is told each start, end and read that failed.
	Say func(format string, a ...any)
	// Keeping, when not nil, is told each listed fleet's keeping state.
	Keeping *KeepingBook
	// Ended, when not nil, is told each time a fleet's worker process
	// returned, and how, before any run again: the Commands it took and did
	// not answer are answered for it.
	Ended func(f Fleet, why string)
	// Ending, when not nil, is told as the workers are ended for good which
	// fleets' have not ended yet, by name, and how long each has to: once
	// they are all told to, again as some end, and with none at the last.
	Ending func(fleets []string, within time.Duration)
}

// Engine is the Engine's host half, as cmd/skein wires it: the list of
// fleets in a state folder, which up and down hand fleets on and off.
type Engine struct {
	List func(state string) FleetList
	// Host is the Host's loop, which a fleet's worker hands its actions to.
	Host HostLoop
	// Hold keeps the starts the Host holds, as a worker's rounds leave them.
	Hold HostHolder
	// Room keeps what a fleet's agents hold of this machine.
	Room RoomKeeper
}
