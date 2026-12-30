package loop

import (
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/domain/roster"
)

// A Handed is one clean stop's prune, handed to its fleet's rounds: the
// session as it was closed, and the config its fleet had then, by which the
// folder is judged whatever the roster says later.
type Handed struct {
	Stopping
	Tree *roster.Tree

	project string
}

// handed is each fleet's closes whose prune is still to be made, oldest
// first, by project, and how many loops of that fleet's rounds take them. It
// is the process's: a Command's close and a round's come from crews of their
// own.
var handed = struct { //nolint:gochecknoglobals // the process's, as its turns are
	sync.Mutex
	loops map[string]int
	by    map[string][]*Handed
}{loops: map[string]int{}, by: map[string][]*Handed{}}

// TakeClosed has project's closes hand their prunes over (HandClosed) until
// end: its rounds run, and start them. What no round came to by then waits
// for the project's next loop in this process.
func TakeClosed(project string) (end func()) {
	add := func(n int) {
		handed.Lock()
		defer handed.Unlock()
		handed.loops[project] += n
	}
	add(1)
	return sync.OnceFunc(func() { add(-1) })
}

// HandClosed keeps the prune of s, closed under tree, for project's rounds
// to start: false, with nothing kept, where none run in this process. A later
// close of the same agent takes the earlier one's place.
func HandClosed(project string, s Stopping, tree *roster.Tree) bool {
	handed.Lock()
	defer handed.Unlock()
	if handed.loops[project] == 0 {
		return false
	}
	forget(project, s.Name)
	handed.by[project] = append(handed.by[project], &Handed{Stopping: s, Tree: tree, project: project})
	return true
}

// NextClosed is project's oldest close whose prune is still to be made, nil
// for none. It stays until Done, or until its agent starts (Claim).
func NextClosed(project string) *Handed {
	handed.Lock()
	defer handed.Unlock()
	if len(handed.by[project]) == 0 {
		return nil
	}
	return handed.by[project][0]
}

// Stands is whether h's agent is still as h closed it: no start of it was
// claimed since, and no later close took its place. Read in the fleet's turn,
// where starts are claimed, it holds until the turn is let go.
func (h *Handed) Stands() bool {
	handed.Lock()
	defer handed.Unlock()
	return slices.Contains(handed.by[h.project], h)
}

// Done takes h away, its prune made or left.
func (h *Handed) Done() {
	handed.Lock()
	defer handed.Unlock()
	handed.by[h.project] = slices.DeleteFunc(handed.by[h.project], func(o *Handed) bool { return o == h })
}

// startsAgain takes away the prune of agent's close: a start of it is claimed.
func startsAgain(project, agent string) {
	handed.Lock()
	defer handed.Unlock()
	forget(project, agent)
}

// forget takes agent's close out of project's, handed held.
func forget(project, agent string) {
	handed.by[project] = slices.DeleteFunc(handed.by[project], func(h *Handed) bool { return h.Name == agent })
}
