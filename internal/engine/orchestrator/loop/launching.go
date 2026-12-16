package loop

import (
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/plan"
)

// launching is each fleet's starts in flight in this process, by project
// and agent: a start claims its agent in the fleet's turn and lets the turn
// go while its folder is made and its launch runs, so a round, or another
// Command, reads the agent as starting, never as one to start again.
var launching = struct { //nolint:gochecknoglobals // the process's, as its turns are
	sync.Mutex
	by map[string]map[string]bool
}{by: map[string]map[string]bool{}}

// Claim claims agent's start in project for this process, answering its
// release, and false, with nothing to release, where a start of agent is
// in flight already. It is taken and let go in the fleet's turn (Turn).
func Claim(project, agent string) (release func(), ok bool) {
	launching.Lock()
	defer launching.Unlock()
	if launching.by[project][agent] {
		return func() {}, false
	}
	if launching.by[project] == nil {
		launching.by[project] = map[string]bool{}
	}
	launching.by[project][agent] = true
	var once sync.Once
	return func() {
		once.Do(func() {
			launching.Lock()
			defer launching.Unlock()
			delete(launching.by[project], agent)
		})
	}, true
}

// Launching is the agents of project whose start is in flight in this
// process, in name order.
func Launching(project string) []string {
	launching.Lock()
	defer launching.Unlock()
	var out []string
	for a := range launching.by[project] {
		out = append(out, a)
	}
	slices.Sort(out)
	return out
}

// markLaunching marks in w each agent of the crew's project whose start is
// in flight and that no live session of the launcher holds yet, and counts
// it against the cap, its kind's max and its team's share, as one that
// runs: its start was admitted, and its launch has not landed. An agent w
// marked already, a kept world's, is counted once.
func (c *Crew) markLaunching(w *plan.World) {
	for _, name := range Launching(c.Roster.Project) {
		o := w.Observed[name]
		if o.Held || o.Launching {
			continue
		}
		o.Launching = true
		w.Observed[name] = o
		c.CountOutside(w, name)
	}
}
