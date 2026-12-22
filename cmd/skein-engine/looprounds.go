package main

// How each fleet's last round ended, where its loop runs in this process. A
// worker process tells its rounds at the door, with their cost; a loop here
// has no cost of its own to tell, so it tells the end alone, and the Engine
// reads from it whether the fleet still needs it (process.Config.LastRound).

import (
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// loopRounds is each fleet's newest round, by the fleet's name. The loops
// tell it, each in its own goroutine, while the Engine's rest reads it.
type loopRounds struct {
	mu   sync.Mutex
	last map[string]spec.EngineRound
}

// ended keeps r as fleet's last round, unless a later one is kept: a round
// left behind by a loop that was ended may tell its end after the next
// loop's (cmd.RoundEnded).
func (l *loopRounds) ended(fleet string, r spec.EngineRound) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if was, ok := l.last[fleet]; ok && was.At.After(r.At) {
		return
	}
	if l.last == nil {
		l.last = map[string]spec.EngineRound{}
	}
	l.last[fleet] = r
}

// of is fleet's last round, false where none has ended.
func (l *loopRounds) of(fleet string) (spec.EngineRound, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.last[fleet]
	return r, ok
}
