package main

// The rounds of each fleet's loop that runs in this process, as the loop
// measures them: the Engine lists them, a loop beside the processes, and reads
// from the newest whether the fleet still needs it (process.Config.LastRound).

import (
	"maps"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// loopRounds is each fleet's measured rounds, by the fleet's name, kept until
// the fleet is let go. The loops add to them, each in its own
// goroutine, while the Engine's rest and its callers read.
type loopRounds struct {
	mu sync.Mutex
	by map[string]*engine.Rounds
	// asked is what was asked of a fleet's and the machine's databases so far,
	// nil where nobody counts it.
	asked func(fleet string) map[string]int64
}

// counts has each round from here on say what it asked of skein-database, as
// asked counts it. It is set before a loop runs.
func (l *loopRounds) counts(asked func(fleet string) map[string]int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.asked = asked
}

// measure is what fleet's rounds are kept in: the one its loop before this
// one had, so a loop run again after a fault does not begin with none, and
// made for its first (cmd.LoopRounds).
func (l *loopRounds) measure(fleet string, made *engine.Rounds) *engine.Rounds {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r, ok := l.by[fleet]; ok {
		return r
	}
	if l.by == nil {
		l.by = map[string]*engine.Rounds{}
	}
	if asked := l.asked; asked != nil {
		made.Database = func() map[string]int64 { return asked(fleet) }
	}
	l.by[fleet] = made
	return made
}

// drop forgets fleet's rounds, for a fleet let go or listed anew
// (spec.KeepingBook.Forgot): a loop that ended by a fault keeps them.
func (l *loopRounds) drop(fleet string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.by, fleet)
}

// of is fleet's last round, false where none has ended: the newest, since
// one left behind by a loop that was ended may be kept after the next loop's.
func (l *loopRounds) of(fleet string) (spec.EngineRound, bool) {
	l.mu.Lock()
	kept := l.by[fleet].Last()
	l.mu.Unlock()
	if len(kept) == 0 {
		return spec.EngineRound{}, false
	}
	return slices.MaxFunc(kept, func(a, b spec.EngineRound) int { return a.At.Compare(b.At) }), true
}

// loops is each fleet's loop as the Engine's own run lists it, by name, in
// the process pid, this one: its last rounds, the Commands it served and
// what its audits found.
func (l *loopRounds) loops(pid int) []spec.EngineProcess {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]spec.EngineProcess, 0, len(l.by))
	for _, fleet := range slices.Sorted(maps.Keys(l.by)) {
		r := l.by[fleet]
		out = append(out, spec.EngineProcess{Role: spec.ProcessLoop, PID: pid, Fleet: fleet, Rounds: r.Last(), Served: r.Served(), Audit: r.Audited()})
	}
	return out
}
