package process

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// The engine hands over the way to the fleets' rows once, before a fleet's
// loop runs inside it, and a Workers with no program runs one: what is
// handed over refuses a name no fleet may have, as the door does.
//
// What it costs when this fails: a loop inside the Engine starts with no
// way to its ledger, or no fleet is worked for at all.
func TestTheRowsAreHandedOverBeforeALoopInsideRuns(t *testing.T) {
	t.Parallel()
	var rows func(context.Context, string, bool) (door.Rows, error)
	hands, looped := 0, make(chan error, 1)
	addr, stop := engine(t, Config{
		HandRows: func(of func(context.Context, string, bool) (door.Rows, error)) { hands++; rows = of },
		Workers: spec.Workers{
			Inside: func(ctx context.Context, _ spec.Fleet) error {
				if rows == nil {
					looped <- errors.New("no rows were handed over before the loop ran")
				} else {
					_, err := rows(ctx, "Not A Name", false)
					looped <- err
				}
				<-ctx.Done()
				return nil
			},
			Env:   func(spec.Fleet) []string { return nil },
			Every: time.Hour, Again: time.Hour, Grace: 10 * time.Second,
		},
	})
	owns(t, addr, "acme", roster(t, "skein.toml"))
	select {
	case err := <-looped:
		if !errors.Is(err, door.ErrInvalid) {
			t.Errorf("the rows of a name no fleet has: %v, want the door's refusal", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("no loop ran inside within a minute")
	}
	if err := stop(); err != nil || hands != 1 {
		t.Errorf("the stop: %v; handed over %d times, want once", err, hands)
	}
}

// The engine stops while an act of a fleet's loop inside it is stuck: the
// stop ends without it, closes the databases once it has waited for the loop,
// and the act, which then ends and writes its line, opens none of them again.
//
// What it costs when this fails: the stop hangs on one fleet's launch, or a
// stopped engine holds a fleet's database open and the next one can't.
func TestAnActLeftAtTheStopOpensNoDatabaseAgain(t *testing.T) {
	t.Parallel()
	dbs := &opened{}
	var rows func(context.Context, string, bool) (door.Rows, error)
	acting, on, wrote := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	addr, stop := engine(t, Config{
		Databases: dbs,
		HandRows:  func(of func(context.Context, string, bool) (door.Rows, error)) { rows = of },
		Workers: spec.Workers{
			Inside: func(ctx context.Context, f spec.Fleet) error {
				return step.Act(ctx, func(ctx context.Context) error {
					close(acting)
					<-on
					_, err := rows(context.WithoutCancel(ctx), f.Name, true)
					wrote <- err
					return err
				})
			},
			Say: func(format string, _ ...any) {
				if format == "%s's worker is ended, and something it had begun has not" {
					dbs.say("the loop is left")
				}
			},
			Env:   func(spec.Fleet) []string { return nil },
			Every: time.Hour, Again: time.Hour, Grace: 20 * time.Millisecond,
		},
	})
	owns(t, addr, "acme", roster(t, "skein.toml"))
	select {
	case <-acting:
	case <-time.After(time.Minute):
		t.Fatal("no loop ran inside within a minute")
	}
	if err := stop(); err != nil {
		t.Errorf("the stop: %v", err)
	}
	close(on)
	if err := <-wrote; !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a write after the stop: %v, want the engine down", err)
	}
	got := dbs.said()
	slices.Sort(got[min(3, len(got)):]) // the databases close side by side
	if want := []string{"open machine", "open acme", "the loop is left", "close acme", "close machine"}; !slices.Equal(got, want) {
		t.Errorf("the engine did %q, want %q", got, want)
	}
}
