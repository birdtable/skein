package main

import (
	"maps"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// askCounts is what this process asked of skein-database so far, each message
// by its name, for each database: what a round asked is what it counts more at
// the round's end than at its start. What is held here and answered from here
// is never in it, and a message sent again until it is answered counts once.
type askCounts struct {
	mu sync.Mutex
	by map[string]map[string]int64 // by the database's name, then the message's
}

// count adds one message named message to database's.
func (a *askCounts) count(database, message string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.by == nil {
		a.by = map[string]map[string]int64{}
	}
	if a.by[database] == nil {
		a.by[database] = map[string]int64{}
	}
	a.by[database][message]++
}

// of is what a round of fleet can have asked: of its own database and of the
// machine's, whoever in this process asked that one.
func (a *askCounts) of(fleet string) map[string]int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := maps.Clone(a.by[spec.DatabaseNameOf("")])
	if out == nil {
		out = map[string]int64{}
	}
	for message, n := range a.by[spec.DatabaseNameOf(fleet)] {
		out[message] += n
	}
	return out
}
