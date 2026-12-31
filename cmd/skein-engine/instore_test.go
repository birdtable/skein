//go:build cgo

package main

import (
	"context"
	"io"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	osmachine "github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/database/answer"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/database/upkeep"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// databases are the Engine's databases with the store in the test's own
// process in skein-database's place: every write and read still goes by the
// Engine's client and its queue, as a message.
type databases struct {
	dirs paths.Dirs
	in   *inStore // nil where the test needs no upkeep and no stream
}

// storeFleet is a fleet's database as the Engine has it, and the writer
// behind it.
type storeFleet struct {
	*fleetDatabase
	w *store.Writer
}

func (b databases) Machine(ctx context.Context) (process.MachineDatabase, error) {
	w, err := store.OpenMachineWriterOn(ctx, b.dirs, spec.MachineShare())
	if err != nil {
		return nil, err
	}
	return holdsProjects(b.dirs.State, b.over(ctx, "", w)), nil
}

func (b databases) Fleet(ctx context.Context, name string) (process.FleetDatabase, error) {
	w, err := store.OpenFleetWriterOn(ctx, b.dirs, name, spec.FleetShare())
	if err != nil {
		return nil, err
	}
	return storeFleet{&fleetDatabase{database: b.over(ctx, name, w)}, w}, nil
}

func (b databases) Has(name string) (bool, error) { return store.HasFleet(b.dirs, name) }

// over is the Engine's client of fleet's database, w answering it. It runs
// until its close, which closes w.
func (b databases) over(ctx context.Context, fleet string, w *store.Writer) *database {
	name := spec.DatabaseNameOf(fleet)
	send := func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		return answer.Message(ctx, w, m), nil
	}
	b.in.opened(fleet, w)
	return newDatabase(context.WithoutCancel(ctx), wiring{name: name, state: b.dirs.State, say: b.in.said, write: send, read: send, letGo: func() {
		b.in.closed(fleet)
		_ = w.Close()
	}})
}

// inStore is what skein-database does beside answering: it tells the moves of
// the databases it has open, and does their upkeep.
type inStore struct {
	*upkeep.Keeper
	say   func(string, ...any)
	moved chan []spec.Moved

	mu   sync.Mutex
	open map[string]*store.Writer // by the fleet's name, "" the machine's
}

func (i *inStore) said(format string, a ...any) {
	if i != nil {
		i.say(format, a...)
	}
}

func (i *inStore) opened(fleet string, w *store.Writer) {
	if i == nil {
		return
	}
	w.Announce(func(moved []spec.Moved) {
		moved = slices.Clone(moved)
		for n := range moved {
			moved[n].Project = fleet
		}
		i.moved <- moved
	})
	i.mu.Lock()
	defer i.mu.Unlock()
	i.open[fleet] = w
}

func (i *inStore) closed(fleet string) {
	if i == nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	delete(i.open, fleet)
}

// moves is the stream: first that each project is to be read again, then each
// move as its writer announces it.
func (i *inStore) moves(ctx context.Context, projects func() []string, do func(spec.Moved)) error {
	for _, p := range projects() {
		do(spec.Moved{Project: p})
	}
	for {
		select {
		case moved := <-i.moved:
			for _, m := range moved {
				do(m)
			}
		case <-ctx.Done():
			return nil
		}
	}
}

// Held are the writers themselves, which the upkeep works on.
func (i *inStore) Held() []spec.HeldDatabase {
	i.mu.Lock()
	defer i.mu.Unlock()
	var all []spec.HeldDatabase
	for _, fleet := range slices.Sorted(maps.Keys(i.open)) {
		all = append(all, spec.HeldDatabase{Name: spec.DatabaseNameOf(fleet), Fleet: fleet, DB: i.open[fleet]})
	}
	return all
}

func (i *inStore) WhileOpen(do func([]spec.HeldDatabase)) { do(i.Held()) }

func (i *inStore) Settled(context.Context, []string) error { return nil }

func (i *inStore) Backup(ctx context.Context, _ spec.HeldDatabases, folder string, keep int) []spec.DatabaseBackup {
	return i.Keeper.Backup(ctx, i, folder, keep)
}

func (i *inStore) Last(_ spec.HeldDatabases, folder string) []spec.DatabaseBackup {
	return i.Keeper.Last(i, folder)
}

func (i *inStore) Export(ctx context.Context, _ io.Closer, fleet, name string) (spec.EngineExported, error) {
	i.mu.Lock()
	w := i.open[fleet]
	i.mu.Unlock()
	return i.Keeper.Export(ctx, w, fleet, name)
}

func (i *inStore) Footprints(ctx context.Context, _ spec.HeldDatabases) []spec.EngineDatabase {
	return i.Keeper.Footprints(ctx, i)
}

// run is the program with those databases.
func run(ctx context.Context, args []string, getenv func(string) string, errw io.Writer, loops func(loopsWiring) fleetLoop) int {
	return runOn(ctx, args, getenv, errw, loops, func(ctx context.Context, d paths.Dirs, _ string, say func(string, ...any)) held {
		ctx, cancel := context.WithCancel(ctx)
		in := &inStore{say: say, moved: make(chan []spec.Moved, 10_000), open: map[string]*store.Writer{}, Keeper: &upkeep.Keeper{
			Disk: upkeep.Databases{Dirs: d, Host: "box"}, Host: "box", Rule: upkeep.RuleIn, Schedule: upkeep.ScheduleIn,
			Tick:    100 * time.Millisecond, // so it looks again soon after the Engine wrote the settings
			Compact: upkeep.CompactRuleOn(func() spec.DiskReading { return osmachine.Disk(d.State) }), Say: say}}
		kept := make(chan struct{})
		go func() {
			defer close(kept)
			in.Keep(ctx, in, in, func() func() { return func() {} })
		}()
		return held{databases: databases{dirs: d, in: in}, upkeep: in, moves: in.moves, end: func() {
			spec.LetGoProjectRows(d.State)
			cancel()
			<-kept
		}}
	})
}

// fleetOf is acme's database under d as the Engine has it, closed as t ends.
func fleetOf(t testing.TB, d paths.Dirs) storeFleet {
	t.Helper()
	db, err := databases{dirs: d}.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db.(storeFleet) //nolint:forcetypeassert // Fleet makes no other
}
