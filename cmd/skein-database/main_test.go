package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// asItself is this test binary's first argument where it is run as
	// skein-database: one started detached is given nothing by its environment.
	asItself = "as-skein-database"
	// asEngine is that argument where it is run as an Engine, which engine is.
	asEngine = "as-skein-engine"
	// stopsAt names, in a child's environment, the step of its start at which
	// skein-database stops for good, once it has printed that step.
	stopsAt = "DATABASE_TEST_STOPS_AT"
	// standsAt names, in a child's environment, the step of its start or of a
	// write at which the skein-database standingAt runs stands still.
	standsAt = "DATABASE_TEST_STANDS_AT"
	// asGuard is asEngine for the Engine guard is.
	asGuard = "as-guarding-engine"
)

// TestMain runs a child as the program, and keeps the run's environment out
// of the tests, which have a HOME of their own.
func TestMain(m *testing.M) {
	if asDatabase() {
		os.Exit(ordered(context.Background()))
	}
	if at := os.Getenv(stopsAt); at != "" {
		os.Exit(run(context.Background(), options{}, os.Getenv, os.Stderr, func(step string) { //nolint:forbidigo // the child's own stderr
			if step == at {
				fmt.Println(step) //nolint:forbidigo // its parent reads it
				select {}
			}
		}))
	}
	if at := os.Getenv(standsAt); at != "" {
		os.Exit(standingAt(context.Background(), at))
	}
	if len(os.Args) == 4 && (os.Args[1] == asEngine || os.Args[1] == asGuard) {
		run := engine
		if os.Args[1] == asGuard {
			run = guard
		}
		if err := run(context.Background(), os.Args[2], os.Args[3]); err != nil {
			fmt.Println(err) //nolint:forbidigo // its parent reads it
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == asItself {
		os.Args = append(os.Args[:1], os.Args[2:]...)
		main()
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// engine is an Engine under the state folder: it has the machine's database
// backed up to the folder to each hour, says so to skein-database, prints a
// line and stays connected until it is killed.
func engine(ctx context.Context, state, to string) error {
	path := filepath.Join(state, spec.EngineLockName)
	l, err := lock.Wait(ctx, path, path+".note")
	if err != nil {
		return err
	}
	if err := l.Note("the test's"); err != nil {
		return err
	}
	c := databaseclient.At(state)
	q := databaseclient.NewQueue(c.To(spec.MachineDatabaseName), 1)
	go q.Run(ctx)
	if err := databaseclient.New(q.Send, "a-run").PutUpkeepSettings(ctx, spec.UpkeepSettings{
		Database: spec.MachineDatabaseName, SetAt: time.Now(),
		Sweep:  spec.SweepRule{KeepDays: 30, From: "[events] keep_days", Every: time.Hour},
		Backup: spec.BackupSchedule{To: to, Every: time.Hour, Keep: 1},
	}); err != nil {
		return err
	}
	if err := c.Settled(ctx, []string{spec.MachineDatabaseName}); err != nil {
		return err
	}
	fmt.Println(asEngine) //nolint:forbidigo // its parent reads it
	select {}
}
