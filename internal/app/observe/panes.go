package observe

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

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

// ErrPaneRow is a pane unread for what its agent's stored row says or lacks,
// and not for the launcher's own word; ErrNoRound is one no round has read in
// its agent's run.
var (
	ErrPaneRow = errors.New("its stored row does not say")
	ErrNoRound = fmt.Errorf("%w: no round has read its pane in this run", ErrPaneRow)
)

// ShownPane is what a round's launcher said of a pane, as the agent's row
// holds it: of the run begun at started.
func ShownPane(hold spec.Holding, err error, started time.Time) *spec.ShownPane {
	p := &spec.ShownPane{Started: started}
	switch {
	case err == nil && hold.Is == spec.HoldHeld:
		p.Pane = spec.PaneHeld
	case err == nil && hold.Is == spec.HoldGone:
		p.Pane, p.Exit = spec.PaneGone, hold.Exit
	default:
		p.Why = cmp.Or(err, errNeither).Error()
	}
	return p
}

// A Round is when a fleet's last round ended, and how long ago that may be
// before a pane it read as running is not known to run.
type Round struct {
	Ended time.Time
	Late  time.Duration
}

// StoredPane is what p, a pane as its agent's row holds it, says at now of
// the run begun at started. One gone in that run is gone however old the word
// is; one held is taken only while the fleet's rounds go on, since a pane that
// ends after the last round is in no row (R5).
func StoredPane(p *spec.ShownPane, started time.Time, last Round, now time.Time) Pane {
	switch {
	case !p.Of(started):
		return Pane{Err: ErrNoRound}
	case p.Pane == spec.PaneGone:
		return Pane{Hold: spec.Holding{Is: spec.HoldGone, Exit: p.Exit}}
	case p.Pane != spec.PaneHeld:
		return Pane{Err: errors.New(cmp.Or(p.Why, errNeither.Error()))}
	case last.Ended.IsZero():
		return Pane{Err: fmt.Errorf("%w: it was running, and no round is known to have ended", ErrPaneRow)}
	case now.Sub(last.Ended) > last.Late:
		return Pane{Err: fmt.Errorf("%w: it was running, and no round has ended since %s", ErrPaneRow, last.Ended.UTC().Format(time.RFC3339))}
	}
	return Pane{Hold: spec.Holding{Is: spec.HoldHeld}}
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
