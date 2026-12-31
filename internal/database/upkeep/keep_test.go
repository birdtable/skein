package upkeep

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// later are databases a program opens while its upkeep runs, after the
// upkeep has looked for them empty times.
type later struct {
	held
	empty int64
	looks atomic.Int64
}

func (l *later) opened() bool { return l.looks.Load() > l.empty }

func (l *later) Held() []spec.HeldDatabase {
	if l.looks.Add(1) <= l.empty {
		return nil
	}
	return l.held
}

func (l *later) WhileOpen(do func([]spec.HeldDatabase)) { do(l.Held()) }

// copying is a Disk that tells copy of each copy.
type copying struct {
	disk
	copy func()
}

func (c copying) Copy(ctx context.Context, db io.Closer, folder, name string, keep int) (string, error) {
	c.copy()
	return c.disk.Copy(ctx, db, folder, name, keep)
}

// The upkeep holds its program for a sweep and for a backup, and lets it go
// after each. While no database is open it holds nothing and says nothing.
//
// What it costs when this fails: skein-database ends in the middle of a
// backup, or its rest begins again each minute and it never ends.
func TestUpkeepHoldsItsProgramOnlyForWork(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"a sweep", "a backup"} { // one at a time: one's hold would hide the other's
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			open := &later{held: held{{Name: "machine"}, {Name: "fleet-acme", Fleet: "acme"}}, empty: 12}
			var holds atomic.Int64 // not yet released
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			worked := func() {
				if holds.Load() == 0 {
					t.Errorf("%s ran, and the program was not held", what)
				}
				cancel()
			}
			k := &Keeper{Tick: time.Millisecond, Host: "box", Disk: copying{copy: worked},
				Say: func(format string, a ...any) {
					if !open.opened() {
						t.Errorf("with nothing open it said "+format, a...)
					}
				}}
			if what == "a sweep" {
				k.Rule = func(context.Context, []spec.HeldDatabase, string) (spec.SweepRule, error) {
					worked()
					return spec.SweepRule{}, spec.ErrNoUpkeepSettings
				}
			} else {
				k.Schedule = func(context.Context, []spec.HeldDatabase) (spec.BackupSchedule, error) {
					return spec.BackupSchedule{To: "/b", Every: time.Hour, Keep: 1}, nil
				}
			}
			k.Keep(ctx, open, open, func() func() {
				if !open.opened() {
					t.Error("the program was held with nothing open")
				}
				holds.Add(1)
				return func() { holds.Add(-1) }
			})
			if n := holds.Load(); n != 0 {
				t.Errorf("%d holds were never released", n)
			}
		})
	}
}
