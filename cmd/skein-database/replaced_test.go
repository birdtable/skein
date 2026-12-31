//go:build cgo

package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/database/upkeep"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// inProcess is a home and a client of the program served in it by this
// process, which it takes for the installed skein-engine.
func inProcess(t *testing.T) (home, *databaseclient.Program) {
	t.Helper()
	return served(t, func(d databases) process.Opener { return d })
}

// served is inProcess with the databases opened by opener.
func served(t *testing.T, opener func(databases) process.Opener) (home, *databaseclient.Program) {
	t.Helper()
	h, sockets := newHome(t), testkit.ShortDir(t)
	all := databases{dirs: h.dirs, say: t.Logf}
	keeper := &upkeep.Keeper{Disk: all.disk("box"), Host: "box", By: spec.DatabaseProgram, Say: t.Logf, Rule: upkeep.RuleIn, Schedule: upkeep.ScheduleIn}
	serving, ended := make(chan struct{}), make(chan error, 1)
	ctx, stop := context.WithCancel(t.Context())
	p := databaseclient.At(h.dirs.State)
	go func() {
		ended <- process.Run(ctx, process.Config{State: h.dirs.State, Sockets: sockets, Start: "then", Build: "a build",
			Databases: opener(all), Machine: "box", Upkeep: keeper.Order, Keep: keeper.Keep,
			Installed: func(context.Context, int) (bool, error) { return true, nil },
			Waiting:   func() (int, error) { return 0, nil },
			Step: func(s string) {
				if s == process.StepServing {
					close(serving)
				}
			}})
	}()
	t.Cleanup(func() {
		p.Close()
		stop()
		<-ended
	})
	select {
	case <-serving:
	case err := <-ended:
		ended <- nil // for the clean-up
		t.Fatalf("it ended as it started: %v", err)
	}
	return h, p
}

// A write stored, never answered and sent again after a restore is refused by
// the running program, though the restored database's own record of what it
// was sent is the backup's and does not know it.
//
// What it costs when this fails: a restore of yesterday's backup holds a
// write of today, made on rows that are gone.
func TestTheRestoredDatabaseStoresNoWriteOfTheReplacedOne(t *testing.T) {
	t.Parallel()
	h, p := inProcess(t)
	at := filepath.Join(h.dirs.State, spec.EngineLockName) // this process is the Engine, the one writer
	l, err := lock.Wait(t.Context(), at, at+".note")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	if err := l.Note("the test's"); err != nil {
		t.Fatal(err)
	}
	var lost atomic.Bool
	q := databaseclient.NewQueue(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		a, err := p.To(spec.MachineDatabaseName)(ctx, m)
		if lost.Load() {
			return spec.DatabaseAnswer{}, databaseclient.ErrNoAnswer
		}
		return a, err
	}, 5)
	q.OnReplaced = q.Reopen
	c, person := databaseclient.New(q.Send, "a run"), databaseclient.New(p.To(spec.MachineDatabaseName), "")
	put := func(name string) error {
		return c.PutUpkeepSettings(t.Context(), spec.UpkeepSettings{Database: "fleet-" + name, SetAt: time.Unix(1, 0), Sweep: spec.SweepRule{KeepDays: 30, From: "[events] keep_days", Every: time.Hour}})
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go q.Run(ctx)
	if err := put("before"); err != nil {
		t.Fatal(err)
	}
	b, err := person.Backup(t.Context(), filepath.Join(filepath.Dir(h.dirs.State), "backups"), 1)
	if err != nil {
		t.Fatal(err)
	}
	lost.Store(true)
	if err := put("after"); !errors.Is(err, databaseclient.ErrNoAnswer) {
		t.Fatalf("a write whose answer is lost: %v", err)
	}
	if _, err := person.Restore(t.Context(), b.Path); err != nil {
		t.Fatal(err)
	}
	lost.Store(false)
	if err := put("unaware"); !errors.Is(err, spec.ErrDatabaseReplaced) {
		t.Errorf("a write made before anyone knew of the restore: %v", err)
	}
	if err := put("again"); err != nil {
		t.Fatal(err)
	}
	held, err := person.UpkeepSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range held {
		names = append(names, s.Database)
	}
	slices.Sort(names)
	if want := []string{"fleet-again", "fleet-before"}; !slices.Equal(names, want) {
		t.Errorf("the restored database holds the writes %q, want %q", names, want)
	}
}
