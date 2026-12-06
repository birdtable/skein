package plan

// up --apply --watch: the reconcile, again, whenever room may have freed.
// It is a standing reconcile a person starts, and each round
// applies only what that round's plan lists, each action logged with its
// reason, so nothing changes that a plan did not show first. Starting it is the consent; stopping it
// (^C) is a person's.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/lines"
	"github.com/birdtable/skein/internal/machine"
)

// A Trigger watches one thing and says, on ch, why a round should run.
// It returns when ctx ends.
type Trigger func(ctx context.Context, ch chan<- string)

// Floor is the timer under every other trigger: a round at least this
// often, whatever else fires.
const Floor = 60 * time.Second

// Gap is the least time between a round's end and the next one a trigger
// starts: the fleet's agents write runs.jsonl all the time, and a round
// started by each line ran rounds back to back, holding the round lock
// that send and park wait on. Triggers within it are one round.
const Gap = 5 * time.Second

// A Watcher runs a round, then waits for a trigger, a held start's own
// lift time, or the floor, and runs the next. Its timers are real, so a
// test runs it in a synctest bubble.
type Watcher struct {
	// Round plans and applies once, and returns the plan it applied.
	Round    func(ctx context.Context, why string) (Plan, error)
	Triggers []Trigger
	Floor    time.Duration
	// Gap, when set, is the least time from a round's end to the next
	// round a trigger starts (Gap, the const); the floor and a held
	// start's lift time are not held back by it.
	Gap time.Duration
	// Rounds, when set, is told each round's trigger and plan.
	Rounds func(why string, p Plan, err error)
}

// Run runs rounds until ctx ends.
func (w *Watcher) Run(ctx context.Context) error {
	ch := make(chan string, 16)
	var wg sync.WaitGroup
	tctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		wg.Wait()
	}()
	for _, t := range w.Triggers {
		wg.Go(func() { t(tctx, ch) })
	}
	floor := w.Floor
	if floor <= 0 {
		floor = Floor
	}
	why := "the watch started"
	for {
		p, err := w.Round(ctx, why)
		if w.Rounds != nil {
			w.Rounds(why, p, err)
		}
		ended := time.Now()
		var lift <-chan time.Time
		if next := p.Next(); next != nil {
			lift = time.After(max(time.Until(*next), time.Second))
		}
		select {
		case <-ctx.Done():
			return nil
		case why = <-ch:
			if !w.gap(ctx, ch, ended) {
				return nil
			}
		case <-lift:
			why = "a held start's limit reset"
		case <-time.After(floor):
			why = "the floor timer"
		}
	}
}

// gap waits until w.Gap has passed since ended, then takes what the
// triggers sent meanwhile as part of the round about to run. false when
// ctx ends first.
func (w *Watcher) gap(ctx context.Context, ch <-chan string, ended time.Time) bool {
	if left := w.Gap - time.Since(ended); left > 0 {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(left):
		}
	}
	for {
		select {
		case <-ch:
		default:
			return true
		}
	}
}

// Changed is a trigger that fires when any of paths changes size or time:
// runs.jsonl after a close or a session's end, the state folder's
// bindings. It reads by stat alone, as the view's events do.
func Changed(poll time.Duration, paths ...string) Trigger {
	return func(ctx context.Context, ch chan<- string) {
		last := stats(paths)
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
			now := stats(paths)
			for i, p := range paths {
				if now[i] != last[i] {
					send(ctx, ch, "changed: "+p)
					break
				}
			}
			last = now
		}
	}
}

// RunsChanged is the watch's trigger on runs.jsonl: it fires when a line
// lands that is not a watch line. Each round writes a watch line, its
// trigger, and a trigger that fired on any change ran the next round at
// once for that line, and the next: a round every poll for as long as the
// watch ran, seen in the first live trial. What a round starts or
// queues still fires one more round, which writes only its watch line, so
// the watch settles. A file that shrank or a line that is not JSON fires.
func RunsChanged(poll time.Duration, path string) Trigger {
	return func(ctx context.Context, ch chan<- string) {
		off := size(path)
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
			now := size(path)
			switch {
			case now == off:
				continue
			case now < off:
				off = now
				send(ctx, ch, "changed: "+filepath.Base(path))
				continue
			}
			lines, read := newLines(path, off, now)
			off += read
			for _, l := range lines {
				var line ledger.Line
				if json.Unmarshal(l, &line) != nil || line.Action != ledger.Watch {
					send(ctx, ch, "changed: "+filepath.Base(path))
					break
				}
			}
		}
	}
}

func size(path string) int64 {
	if st, err := os.Stat(path); err == nil {
		return st.Size()
	}
	return 0
}

// newLines is the whole lines of path between from and to, at most 1 MiB
// of them, and how many bytes they took: a line still being written waits
// for the next look, and one past ledger.MaxLine is passed over.
func newLines(path string, from, to int64) ([][]byte, int64) {
	f, err := os.Open(path) //nolint:gosec // skein's own runs.jsonl
	if err != nil {
		return nil, 0
	}
	defer f.Close() //nolint:errcheck // read-only
	var out [][]byte
	next, _, _ := lines.From( //nolint:errcheck // a read that fails gives what came before it
		io.NewSectionReader(f, from, min(to-from, 1<<20)), from, ledger.MaxLine, func(l []byte, _ int64) {
			if len(bytes.TrimSpace(l)) > 0 {
				out = append(out, append([]byte(nil), l...))
			}
		})
	return out, next - from
}

type stat struct {
	size int64
	mod  time.Time
	ok   bool
}

func stats(paths []string) []stat {
	out := make([]stat, len(paths))
	for i, p := range paths {
		if st, err := os.Stat(p); err == nil {
			out[i] = stat{size: st.Size(), mod: st.ModTime(), ok: true}
		}
	}
	return out
}

func send(ctx context.Context, ch chan<- string, why string) {
	select {
	case ch <- why:
	case <-ctx.Done():
	}
}

// Freed is a trigger that fires when what is available climbs back over
// floor: the memory sample crossing back, read every poll.
func Freed(poll time.Duration, read func(state string) machine.Info, state string, floor int64) Trigger {
	return func(ctx context.Context, ch chan<- string) {
		below := false
		for {
			in := read(state)
			if in.Available != nil {
				now := *in.Available < floor
				if below && !now {
					send(ctx, ch, "memory freed: back above the floor")
				}
				below = now
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
		}
	}
}
