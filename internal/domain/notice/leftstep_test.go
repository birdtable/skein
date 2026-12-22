package notice

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// A round whose step was left sends nothing; one left while a send is on its
// way keeps the row that says it went, so the next round sends it to no one
// again.
//
// What it costs when this fails: a person is pushed twice about the one
// thing, by a round its fleet gave up on and by the next.
func TestASendAndItsRowsAreOneActOfTheStep(t *testing.T) {
	t.Parallel()
	push := &formation.Notify{Routes: []formation.NotifyRoute{toOperator("", formation.NoticeAsk)}}
	f := newFleet()
	round := func(send func()) Round {
		return Round{Project: "acme", Notify: push, Now: noon(), Asks: []Ask{waiting()}, Store: f.store,
			Send: func(context.Context, []spec.Notice, string) error { send(); return nil }}
	}
	res, err := round(func() { t.Error("a step that was left sent a notice") }).Run(leftstep.Context(t))
	if err != nil || !errors.Is(errors.Join(res.Errs...), step.ErrLeft) {
		t.Errorf("a round of a step that was left: %+v %v, want its send refused", res, err)
	}
	left := make(chan struct{})
	sends := 0
	err = step.Run(t.Context(), step.Limits{Limit: 50 * time.Millisecond, Late: func(int) { close(left) }}, func(ctx context.Context) error {
		_, err := round(func() { sends++; <-left }).Run(ctx)
		return err
	})
	if !errors.Is(err, step.ErrLeft) || sends != 1 {
		t.Fatalf("the round left as it sent: %v, %d sends, want one", err, sends)
	}
	if res := f.round(t, push, noon().Add(time.Second), waiting()); len(f.sends) != 0 {
		t.Errorf("the next round sent it again: %+v %+v", res, f.sends)
	}
}
