package plan

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// launchingUntil is a launcher whose start is under way until on is closed,
// each start an act of its caller's step, as the machine's is.
type launchingUntil struct {
	*fakelauncher.Launcher
	on <-chan struct{}
}

func (l launchingUntil) Start(ctx context.Context, project, agent string, c spec.Command) (h spec.Handle, err error) {
	err = step.Act(ctx, func(context.Context) error {
		<-l.on
		h, err = l.Launcher.Start(context.WithoutCancel(ctx), project, agent, c)
		return err
	})
	return h, err
}

// A round left behind as it launches an agent still keeps the session's id
// and the ledger's line, whose writes a step that was left is refused; one
// left before the launch makes none, records none, and gives its place in
// the machine's room back.
//
// What it costs when this fails: an agent runs that nothing says was
// started, and the next round starts it a second time in the same worktree;
// or a place is held for a start nobody makes, and others wait on it.
func TestALaunchIsNotPartedFromItsRecord(t *testing.T) {
	t.Parallel()
	left, before := make(chan struct{}), make(chan struct{})
	close(before)
	for name, c := range map[string]struct {
		on   chan struct{}
		in   func(do func(context.Context)) // runs do in a step that is left
		did  []string
		took bool // the place in the machine's room
	}{
		"left as it launches": {left, func(do func(context.Context)) {
			err := step.Run(t.Context(), step.Limits{Limit: 50 * time.Millisecond, Late: func(int) { close(left) }}, func(ctx context.Context) error { do(ctx); return nil })
			if !errors.Is(err, step.ErrLeft) {
				t.Errorf("the round ended %v, want it left", err)
			}
		}, []string{"kept", spec.LedgerStarted}, true},
		"left before": {before, func(do func(context.Context)) { do(leftstep.Context(t)) }, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := &applied{l: fakelauncher.New()}
			d := x.deps()
			d.Launcher = launchingUntil{x.l, c.on}
			var did []string
			wrote := func(ctx context.Context, what string) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return step.Act(ctx, func(context.Context) error { did = append(did, what); return nil })
			}
			d.Launched = func(ctx context.Context, _ Agent, _ string) error { return wrote(ctx, "kept") }
			d.Log = func(ctx context.Context, l spec.LedgerLine) error { return wrote(ctx, l.Action) }
			var places []bool
			d.Room = func(context.Context, Agent, Action) (func(bool), error) {
				return func(launched bool) { places = append(places, launched) }, nil
			}
			c.in(func(ctx context.Context) {
				_, err := d.start(ctx, "acme", agent("hub", "lead", "", "", 0, 0), Action{Do: Start, Agent: "hub", Reason: "declared, not running"}, Observed{})
				if (err == nil) != c.took {
					t.Errorf("the start ended %v", err)
				}
			})
			if !slices.Equal(did, c.did) || (len(x.l.Calls) > 0) != c.took {
				t.Errorf("it launched %v and wrote %v, want %v", x.l.Calls, did, c.did)
			}
			if !slices.Equal(places, []bool{c.took}) {
				t.Errorf("its place in the machine's room was told %v, want once, %v", places, c.took)
			}
		})
	}
}
