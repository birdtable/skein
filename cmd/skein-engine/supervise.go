package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// startsAtOnce is how many starts of skein-database may follow one another,
	// and startEvery how often one more may after them: one that ends as it
	// starts is not started in a circle.
	startsAtOnce = 3
	startEvery   = 10 * time.Second
)

// A supervisor has skein-database run for the Engine, whoever finds it gone:
// all who ask at once wait for the one start.
type supervisor struct {
	ctx context.Context //nolint:containedctx // the Engine's run: a start one caller asked for goes on for the others when it leaves
	run func(context.Context) error
	one singleflight.Group
}

// Up answers once skein-database answers, or why it can't be had.
func (s *supervisor) Up(ctx context.Context) error {
	up := s.one.DoChan("", func() (any, error) { return nil, s.run(s.ctx) })
	select {
	case r := <-up:
		return r.Err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// startsDatabase starts the skein-database beside engine, this program, where
// none answers, on what the machine file under d says at that start.
func startsDatabase(d paths.Dirs, engine string) func(context.Context) error {
	limit := &startLimit{most: startsAtOnce, every: startEvery}
	s := databaseclient.Starter{
		State: d.State,
		Start: func() (spec.EngineStarted, error) {
			if err := limit.take(time.Now()); err != nil {
				return spec.EngineStarted{}, err
			}
			return proc.StartDatabase(appengine.DatabaseBeside(engine), filepath.Join(d.State, names.Engine, spec.DatabasePanicFile), databaseArgs(d))
		},
		End: proc.EndDatabase,
	}
	return func(ctx context.Context) error {
		p, err := s.Up(ctx)
		if err == nil {
			p.Close() // the callers have connections of their own
		}
		return err
	}
}

// databaseArgs is what the machine file under d says skein-database is started
// with: the defaults without a file, or with one that does not read, which the
// Engine's other reads of it say.
func databaseArgs(d paths.Dirs) []string {
	var c roster.Machine
	if path, err := d.MachineFile(); err == nil {
		if read, err := rostertree.ReadMachine(path); err == nil {
			c = read
		}
	}
	return appengine.DatabaseArgs(c)
}

// A startLimit lets most starts follow one another, and one more each every.
type startLimit struct {
	most  int
	every time.Duration

	mu   sync.Mutex
	paid time.Time // when the starts so far, one each every, are all spent
}

// take is a start at now, or why it has to wait.
func (l *startLimit) take(now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.paid.Before(now) {
		l.paid = now
	}
	if l.paid.Sub(now) > time.Duration(l.most-1)*l.every {
		return fmt.Errorf("it was started %d times in a row and did not stay up, so the next start waits up to %s", l.most, l.every)
	}
	l.paid = l.paid.Add(l.every)
	return nil
}
