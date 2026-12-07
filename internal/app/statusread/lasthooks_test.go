package statusread

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

type lastRead struct {
	spec.EngineReads
	read func(context.Context) ([]spec.LastHook, error)
}

func (r lastRead) LastHooks(ctx context.Context, _ spec.LastHooksAsk) ([]spec.LastHook, error) {
	return r.read(ctx)
}

// A fleet has its rows, on the Engine's list or not; an Engine that refuses
// and one that never answers add none, the last within the deadline.
//
// What it costs when this fails: status hangs on a stuck Engine.
func TestAnEngineThatDoesNotAnswerAddsNoHookRows(t *testing.T) {
	t.Parallel()
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	row := []spec.LastHook{{Session: "s1"}}
	for _, c := range []struct {
		name string
		read func(context.Context) ([]spec.LastHook, error)
		want int
	}{
		{"answers", func(context.Context) ([]spec.LastHook, error) { return row, nil }, 1},
		{"down", func(context.Context) ([]spec.LastHook, error) { return row, errors.New("down") }, 0},
		{"no answer", func(context.Context) ([]spec.LastHook, error) { <-hang; return row, nil }, 0},
	} {
		l := LastHooks{
			Reads: func(string) spec.EngineReads { return lastRead{read: c.read} },
		}
		if got := l.For("tidy")(t.Context(), nil, time.Time{}, time.Now()); len(got) != c.want {
			t.Errorf("%s: %+v, want %d rows", c.name, got, c.want)
		}
	}
}
