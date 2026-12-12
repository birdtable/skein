package process

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobber is a database whose writer says what its lanes are doing.
type jobber interface{ Jobs() []spec.JobState }

// Jobs is what the Engine's background jobs are doing: the machine's writer
// and its intake lane, and each owned fleet's, by name ("writer", then
// "writer skein"). A database that says nothing of its lanes is a row that
// says so, unread. Nothing here is a count the Engine did not read: the hook's
// p99 is nil, since the Engine reads it from the door's table, which only the door holds.
func (f *Fleets) Jobs() spec.EngineJobs {
	f.mu.Lock()
	machine := f.machine
	names := make([]string, 0, len(f.dbs))
	for n := range f.dbs {
		names = append(names, n)
	}
	dbs := make(map[string]jobber, len(f.dbs))
	for n, db := range f.dbs {
		if j, ok := db.(jobber); ok {
			dbs[n] = j
		}
	}
	f.mu.Unlock()
	slices.Sort(names)
	out := spec.EngineJobs{Contract: spec.DoorVersion, Jobs: []spec.JobState{}, Waiting: []spec.WaitingRow{}}
	if j, ok := machine.(jobber); ok {
		out.Jobs = append(out.Jobs, j.Jobs()...)
	}
	for _, n := range names {
		j, ok := dbs[n]
		if !ok {
			out.Jobs = append(out.Jobs, spec.JobState{Name: "writer " + n, Unread: "its database does not say what its writer does"})
			continue
		}
		for _, s := range j.Jobs() {
			s.Name = strings.TrimSpace(s.Name + " " + n)
			out.Jobs = append(out.Jobs, s)
		}
	}
	if f.keeping != nil {
		out.Jobs = append(out.Jobs, f.keeping.Measures()...)
	}
	return out
}
