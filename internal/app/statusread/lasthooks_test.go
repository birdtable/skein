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

// A fleet on the Engine's list has its rows; one off it, an Engine that
// refuses and one that never answers add none, the last within the deadline.
//
// What it costs when this fails: status hangs on a stuck Engine.
func TestAnEngineThatDoesNotAnswerAddsNoHookRows(t *testing.T) {
	t.Parallel()
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	row := []spec.LastHook{{Session: "s1"}}
	for _, c := range []struct {
		name, project string
		read          func(context.Context) ([]spec.LastHook, error)
		want          int
	}{
		{"listed", "acme", func(context.Context) ([]spec.LastHook, error) { return row, nil }, 1},
		{"not listed", "tidy", func(context.Context) ([]spec.LastHook, error) { return row, nil }, 0},
		{"down", "acme", func(context.Context) ([]spec.LastHook, error) { return row, errors.New("down") }, 0},
		{"no answer", "acme", func(context.Context) ([]spec.LastHook, error) { <-hang; return row, nil }, 0},
	} {
		l := LastHooks{
			List:  func(string) spec.FleetList { return listed{{Name: "acme"}} },
			Reads: func(string) spec.EngineReads { return lastRead{read: c.read} },
		}
		if got := l.For(c.project)(t.Context(), nil, time.Time{}, time.Now()); len(got) != c.want {
			t.Errorf("%s: %+v, want %d rows", c.name, got, c.want)
		}
	}
}
