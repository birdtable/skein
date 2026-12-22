package loop

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	speccontract "github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/plan"
)

// hangs runs do in a step that is left while do still runs, and answers
// once it is left: end lets do go on, and returns once do did.
func hangs(t *testing.T, do func(ctx context.Context, hang func())) (end func()) {
	t.Helper()
	held, on, ended := make(chan struct{}), make(chan struct{}), make(chan struct{})
	ctx, stop := context.WithCancel(t.Context())
	go func() { <-held; stop() }()
	_ = step.Run(ctx, step.Limits{}, func(ctx context.Context) error { // it is left, which is the case
		defer close(ended)
		do(ctx, func() { close(held); <-on })
		return nil
	})
	return func() { close(on); <-ended }
}

// takes is whether take has its lock within a second.
func takes(t *testing.T, take func(context.Context) (func(), bool)) (func(), bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	return take(ctx)
}

// A round that hangs and is left lets go of its fleet's turn and of the
// starts it claimed, and coming back later it lets go of neither again: the
// round that has them since keeps them.
//
// What it costs when this fails: one hung round and its fleet has no round
// and no start until the Engine starts again; or two rounds of one fleet
// apply side by side, and an agent is started twice.
func TestALeftRoundLetsGoOfItsTurnAndItsClaimsOnce(t *testing.T) {
	t.Parallel()
	for name, take := range map[string]func(context.Context) (func(), bool){
		"the turn": func(ctx context.Context) (func(), bool) { return Turn(ctx, "left-turn") },
		"a claim":  func(ctx context.Context) (func(), bool) { return Claim(ctx, "left-claim", "builder") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			end := hangs(t, func(ctx context.Context, hang func()) {
				release, ok := take(ctx)
				if !ok {
					t.Error("it was not taken in a step")
				}
				hang()
				release()
			})
			release, ok := takes(t, take)
			if !ok {
				t.Fatal("it is held by a round that was left")
			}
			end()
			if _, ok := takes(t, take); ok {
				t.Error("the round that was left let go of the next one's")
			}
			release()
			if release, ok = takes(t, take); !ok {
				t.Error("it is not let go by the round that has it")
			}
			release()
		})
	}
}

// hungRoom is a room whose read hangs.
type hungRoom struct {
	*speccontract.Kept
	hang func()
}

func (r hungRoom) RoomHeld(context.Context, string) ([]spec.RoomHolding, error) {
	r.hang()
	return nil, nil
}

// A start that hangs as it reads the machine's room lets go of the machine's
// turn once its round is left.
//
// What it costs when this fails: one fleet's hung read and no fleet on the
// machine starts an agent until the Engine starts again.
func TestALeftStartLetsGoOfTheMachinesTurn(t *testing.T) {
	t.Parallel()
	const path = "/state/_machine/room.lock"
	lock := &machine.Fake{}
	end := hangs(t, func(ctx context.Context, hang func()) {
		turn := RoomTurn{Locker: lock, Path: path, Wait: time.Second, Guards: new(contract.Registry), Room: hungRoom{Kept: &speccontract.Kept{}, hang: hang},
			Machine: "box", Project: "acme", Now: time.Now}
		_, _ = turn.Take(ctx, plan.Agent{Name: "builder"}, plan.Action{Do: plan.Start, Agent: "builder"}) // what the lock does is the case
	})
	defer end()
	held, err := lock.Lock(path, 0)
	if err != nil {
		t.Fatalf("the machine's turn is held by a start whose round was left: %v", err)
	}
	if err := held.Release(); err != nil {
		t.Error(err)
	}
}
