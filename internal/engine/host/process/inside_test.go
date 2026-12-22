package process

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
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
		Hand: func(of func(context.Context, string, bool) (door.Rows, error)) { hands++; rows = of },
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
