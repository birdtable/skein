package spec

import (
	"sync"
	"time"
)

// Step is one moment of a job's way to its slot: a throwaway measurement.
type Step struct {
	Name string
	At   time.Time
}

var (
	stepMu sync.Mutex //nolint:gochecknoglobals // throwaway
	steps  []Step     //nolint:gochecknoglobals // throwaway
)

// Mark notes a step.
func Mark(name string) {
	stepMu.Lock()
	defer stepMu.Unlock()
	steps = append(steps, Step{name, time.Now()})
}

// Marks hands back the steps so far and starts anew.
func Marks() []Step {
	stepMu.Lock()
	defer stepMu.Unlock()
	got := steps
	steps = nil
	return got
}
