package plan

// A fleet's rounds in the Engine's worker: the reconcile, again, whenever
// room may have freed. Each round applies only what that round's plan
// lists, each action logged with its reason, so nothing changes that a plan
// did not show first. The start that hands the fleet to the Engine is the
// consent, and the stop of its last agent takes it back.

import (
	"context"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// RoundWatchdog bounds a fleet's rounds by [engine] round_limit, as the binary
// wires it: past that it writes every goroutine's stack to the Engine's log
// and ends the one fleet's loop, whose step ctx is (engine/host/worker).
var RoundWatchdog func(ctx context.Context, state, fleet string, limit time.Duration) func(why string) (done func()) //nolint:gochecknoglobals // the binary's wiring, one adapter a file

// Watchdog is RoundWatchdog for one fleet, nil where the binary wires none,
// as in a test, so the Watcher runs its rounds unbounded.
func Watchdog(ctx context.Context, state, fleet string, limit time.Duration) func(why string) (done func()) {
	if RoundWatchdog == nil {
		return nil
	}
	return RoundWatchdog(ctx, state, fleet, limit)
}

// A Trigger watches one thing and says, on ch, what happened that a round
// should run for. It returns when ctx ends.
type Trigger func(ctx context.Context, ch chan<- Event)

// Floor is the timer under every other trigger: a round at least this
// often, whatever else fires.
const Floor = 60 * time.Second

// NoFloor is a Watcher's Every for no floor at all: [engine] safety_round
// off, the rounds run only on a trigger.
const NoFloor time.Duration = -1

// Gap is the least time between a round's end and the next one a trigger
// starts: the fleet's agents write the ledger all the time, and a round
// started by each line ran rounds back to back, holding the fleet's turn
// that the worker's Commands wait on. Triggers within it are one round.
//
// It is the least: a round that took long is followed by a longer one
// (spec.GapAfter), which an event of AtOnce ends.
const Gap = spec.RoundGap

// A Watcher runs a round, then waits for a trigger or the floor, and runs
// the next. A time the plan comes due on its own (Plan.Clocks) is a trigger's
// to keep. Its timers are real, so a test runs it in a synctest bubble.
type Watcher struct {
	// Round plans and applies once for what woke it, and returns the plan it
	// applied.
	Round    func(ctx context.Context, w Wake) (Plan, error)
	Triggers []Trigger
	// Aside, when set, is handed each event before it wakes a round, between
	// rounds, and is true for one it dealt with itself, which wakes none.
	Aside func(ctx context.Context, e Event) bool
	Floor time.Duration
	// Every, when set, is the floor read again before each wait: the
	// safety round, machine.toml's [engine] safety_round or else the
	// roster's [sweep] every, which a person may change while it runs.
	// NoFloor turns the floor off; 0 keeps it as it was.
	Every func() time.Duration
	// Gap, when set, is the least time from a round's end to the next
	// round a trigger starts (Gap, the const), longer after a long round;
	// the floor is not held back by it.
	Gap time.Duration
	// AtOnce, when set, is whether an event ends the gap: the next round
	// runs then, with the events that came by it, however long the last took.
	AtOnce func(ctx context.Context, e Event) bool
	// Rests, when set, is asked once, the triggers followed by then, whether
	// the first round is left to the first event or the floor: nothing moved
	// since a round that left nothing to do. Else a round runs at once.
	Rests func(ctx context.Context) bool
	// Rounds, when set, is told each round's trigger and plan.
	Rounds func(why string, p Plan, err error)
	// Watchdog, when set, is told each round as it starts, Rounds' telling
	// included, and the func it returns as that round ends.
	Watchdog func(why string) (done func())
}

// Run runs rounds until ctx ends.
func (w *Watcher) Run(ctx context.Context) error {
	ch := make(chan Event, 16)
	var wg sync.WaitGroup
	tctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		wg.Wait()
	}()
	for _, t := range w.Triggers {
		wg.Go(func() { _ = step.Guard(ctx, func() error { t(tctx, ch); return nil })() }) //nolint:errcheck // a panic has ended the step, which says it
	}
	floor := w.Floor
	if floor <= 0 {
		floor = Floor
	}
	wake := Wake{Why: "the rounds started"}
	for rests := w.Rests != nil && w.Rests(ctx); ; rests = false {
		began := time.Now()
		if !rests {
			w.round(ctx, wake)
		}
		ended := time.Now()
		if w.Every != nil {
			if d := w.Every(); d != 0 {
				floor = d
			}
		}
		var ok bool
		if wake, ok = w.wait(ctx, ch, ended.Add(spec.GapAfter(w.Gap, ended.Sub(began))), floor); !ok {
			return nil
		}
	}
}

// round runs the round wake woke, bounded and told.
func (w *Watcher) round(ctx context.Context, wake Wake) {
	done := func() {}
	if w.Watchdog != nil {
		done = w.Watchdog(wake.Why)
	}
	p, err := w.Round(ctx, wake)
	if w.Rounds != nil {
		w.Rounds(wake.Why, p, err)
	}
	done()
}

// wait is what wakes the next round: an event no Aside took, with those that
// came until the gap ends at until, or the floor, 0 or less for none. false
// when ctx ends first.
func (w *Watcher) wait(ctx context.Context, ch <-chan Event, until time.Time, floor time.Duration) (Wake, bool) {
	var safety <-chan time.Time
	if floor > 0 {
		safety = time.After(floor)
	}
	for {
		select {
		case <-ctx.Done():
			return Wake{}, false
		case first := <-ch:
			if w.aside(ctx, first) {
				continue
			}
			rest, ok := w.gap(ctx, ch, first, until)
			if !ok {
				return Wake{}, false
			}
			return WakeOf(first, slices.DeleteFunc(rest, func(e Event) bool { return w.aside(ctx, e) })...), true
		case <-safety:
			return Wake{Why: "the safety round"}, true
		}
	}
}

// aside is whether e was w.Aside's, and done.
func (w *Watcher) aside(ctx context.Context, e Event) bool { return w.Aside != nil && w.Aside(ctx, e) }

// gap takes the events the triggers send until until, or until AtOnce takes
// one, first among them, and those sent by then, for the round about to run.
// It takes each as it comes: ch holds few, and a
// trigger that waits for room in it would send the rest after the round began,
// for a round more. false when ctx ends first.
func (w *Watcher) gap(ctx context.Context, ch <-chan Event, first Event, until time.Time) (rest []Event, ok bool) {
	over := time.After(time.Until(until))
	for last := first; !w.atOnce(ctx, last); {
		select {
		case <-ctx.Done():
			return nil, false
		case e := <-ch:
			rest, last = append(rest, e), e
			continue
		case <-over:
		}
		break
	}
	for {
		select {
		case e := <-ch:
			rest = append(rest, e)
		default:
			return rest, true
		}
	}
}

// atOnce is whether e ends the gap.
func (w *Watcher) atOnce(ctx context.Context, e Event) bool {
	return w.AtOnce != nil && w.AtOnce(ctx, e)
}

// Changed is a trigger that fires when any of paths changes size or time:
// the roster, the state folder's bindings. It reads by stat alone, as the view's events do.
func Changed(poll time.Duration, paths ...string) Trigger {
	return func(ctx context.Context, ch chan<- Event) {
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
					send(ctx, ch, Event{Why: "changed: " + p})
					break
				}
			}
			last = now
		}
	}
}

// A Ledger reads a fleet's ledger as it stands: its lines past the first
// after, how many it holds in all, and how many did not parse. A poll that
// holds after lines is handed only the lines since.
type Ledger func(after int) (tail []spec.LedgerLine, total, bad int, err error)

// LedgerOf is project's ledger under d, as the build wired it: its own
// tail where the book reads one, else every line, cut.
func LedgerOf(d paths.Dirs, project string) Ledger {
	return func(after int) ([]spec.LedgerLine, int, int, error) {
		b, err := spec.WiredLedgerBook(d.State)
		if err != nil {
			return nil, 0, 0, err
		}
		if t, ok := b.(spec.LedgerTail); ok {
			return t.LedgerLinesAfter(project, after)
		}
		lines, bad, err := b.LedgerLines(project)
		if err != nil {
			return nil, 0, bad, err
		}
		var tail []spec.LedgerLine
		if after < len(lines) {
			tail = lines[max(after, 0):]
		}
		return tail, len(lines), bad, nil
	}
}

// LedgerPastOf is LedgerOf for a process that holds none of the chain:
// each read asks only for the lines past after, where the book can, so
// learning whether the ledger moved past a kept place never asks for it
// whole.
func LedgerPastOf(d paths.Dirs, project string) Ledger {
	whole := LedgerOf(d, project)
	return func(after int) ([]spec.LedgerLine, int, int, error) {
		b, err := spec.WiredLedgerBook(d.State)
		if err != nil {
			return nil, 0, 0, err
		}
		if p, ok := b.(spec.LedgerPast); ok {
			return p.LedgerLinesPast(project, after)
		}
		return whole(after)
	}
}

// where is how far a ledger had got at one read: its lines, those that did
// not parse, and the error where it was not read.
type where struct {
	lines, bad int
	err        error
}

// since is what read holds past was, and whether another command applied
// something in it: a line that is not a watch's own, a ledger cut short or a
// line that does not read.
func since(read Ledger, was where) (where, bool) {
	return sinceBut(read, was, func(action string) bool { return action == spec.LedgerWatch })
}

// sinceBut is since with the lines that apply nothing the ones still says.
func sinceBut(read Ledger, was where, still func(action string) bool) (where, bool) {
	tail, total, bad, err := read(was.lines)
	if err != nil {
		return where{err: err}, false
	}
	now := where{lines: total, bad: bad}
	if total < was.lines || bad > was.bad {
		return now, true
	}
	for _, l := range tail {
		if !still(l.Action) {
			return now, true
		}
	}
	return now, false
}

// RunsChanged is the watch's trigger on the ledger: it fires when a line
// lands that is not a watch line. Each round writes a watch line, its
// trigger, and a trigger that fired on any change ran the next round at
// once for that line, and the next: a round every poll for as long as the
// watch ran, seen in the first live trial. What a round starts or
// queues still fires one more round, which writes only its watch line, so
// the watch settles. A ledger that cannot be read fires nothing.
//
// Its baseline is the ledger as it stands when the trigger is made, before
// the first of the worker's rounds, and not when its goroutine first
// runs: on a loaded machine that read can come late, and a line that landed in
// between (a stand-down's closes) was in the baseline and ran no round until
// the floor.
func RunsChanged(poll time.Duration, read Ledger) Trigger {
	last, _ := since(read, where{})
	return func(ctx context.Context, ch chan<- Event) {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
			now, moved := since(read, last)
			if now.err != nil {
				continue
			}
			// after a first read that failed, anything may have landed
			if moved || last.err != nil {
				send(ctx, ch, Event{Why: "changed: the history"})
			}
			last = now
		}
	}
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

func send(ctx context.Context, ch chan<- Event, e Event) {
	select {
	case ch <- e:
	case <-ctx.Done():
	}
}

// Freed is a trigger that fires when what is available climbs back over
// floor: the memory sample crossing back, read every poll, and only while
// waiting says a start waits on memory (Plan.OnMemory): a fleet with no
// start queued on memory reads none.
func Freed(poll time.Duration, read func(state string) spec.MachineInfo, state string, floor int64, waiting func() bool) Trigger {
	return func(ctx context.Context, ch chan<- Event) {
		below := false
		for {
			if waiting() {
				in := read(state)
				if in.Available != nil {
					now := *in.Available < floor
					if below && !now {
						send(ctx, ch, Event{Why: "memory freed: back above the floor"})
					}
					below = now
				}
			} else {
				below = false
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
		}
	}
}
