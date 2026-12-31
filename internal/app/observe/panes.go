package observe

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// panesAtOnce is how many sessions a read asks its launcher about at once.
// A launcher may answer one workspace a call, about 1.7 s each on a loaded Mac,
// so a fleet's sessions asked in turn took 14 s of every send and park.
const panesAtOnce = 8

// errNeither is why a pane is unread whose launcher gave no error either.
var errNeither = errors.New("it read neither held nor gone")

// A Pane is what a launcher said of one session: held, or gone with its
// exit, or Err, its own, where it could not say.
type Pane struct {
	Hold spec.Holding
	Err  error
}

// Panes is each of agents' panes as l says it, by name. One l holds nothing
// of is gone with no exit. Where l could not list, every pane is unread with
// l's error, never gone (R5).
func Panes(ctx context.Context, l spec.Launcher, project string, agents []string) map[string]Pane {
	out := make(map[string]Pane, len(agents))
	held, err := Held(ctx, l, project)
	for _, a := range agents {
		out[a] = Pane{Hold: spec.Holding{Is: spec.HoldGone}, Err: err}
	}
	if err != nil {
		return out
	}
	var ask []spec.Handle
	for _, a := range agents {
		if i := slices.IndexFunc(held, func(h spec.Handle) bool { return h.Agent == a }); i >= 0 {
			ask = append(ask, held[i])
		}
	}
	for i, p := range PanesOf(ctx, l, ask) {
		if p.Err == nil && p.Hold.Is == spec.HoldUnread {
			p.Err = errNeither
		}
		out[ask[i].Agent] = p
	}
	return out
}

// Held is what l holds of project. A launcher this build does not run has
// started nothing, so it holds nothing: what runs by hand is in the runtime's
// own list, which the plan leaves, and each start says the command it would
// have run.
func Held(ctx context.Context, l spec.Launcher, project string) ([]spec.Handle, error) {
	h, err := l.List(ctx, project)
	if errors.Is(err, spec.ErrNotRun) || errors.Is(err, spec.ErrNotBuilt) {
		return nil, nil
	}
	return h, err
}

// PanesOf is l's word on each of held, in held's order, asked panesAtOnce at
// a time.
func PanesOf(ctx context.Context, l spec.Launcher, held []spec.Handle) []Pane {
	out := make([]Pane, len(held))
	room := make(chan struct{}, panesAtOnce)
	var wg sync.WaitGroup
	for i, h := range held {
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			// a panic is this session's error too: its hold is unread, never gone
			out[i].Err = step.Guard(ctx, func() (err error) {
				out[i].Hold, _, err = l.State(ctx, h)
				return err
			})()
		})
	}
	wg.Wait()
	return out
}
