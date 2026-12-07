// Package loop is a fleet's round: the fleet's turn in the Engine's
// worker, taken while a round plans and applies, the round's end, which hands the notes a send left
// to their agents' hooks, and its watch step, which tells the stalls and
// waits it found. It is a package of its own so that every program that runs
// a round imports the same steps. What a round plans and applies is read by
// the command that runs it and handed in as plain values.
package loop

import (
	"context"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/watch"
)

// Say prints one line of a round: the command's info line or its warning.
type Say func(format string, a ...any)

// turns is each fleet's turn in this process, by project: a channel of
// one, full while a round or a Command holds it.
var turns sync.Map //nolint:gochecknoglobals // the process's, one per fleet

// Turn waits for project's turn in this process, the Engine's worker,
// whose rounds and the Commands it applies each take it, one at a time: a
// round's plan and its apply see no Command's between them. It answers the
// turn's release, and false, with nothing to release, where ctx ended
// first.
func Turn(ctx context.Context, project string) (release func(), ok bool) {
	v, _ := turns.LoadOrStore(project, make(chan struct{}, 1))
	turn, _ := v.(chan struct{}) //nolint:errcheck // turns holds only these
	select {
	case turn <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-turn }) }, true
	case <-ctx.Done():
		return func() {}, false
	}
}

// Running is each of agents that runs, held and alive in observed, with its
// state: the agents a round's end may nudge.
func Running(agents []plan.Agent, observed map[string]plan.Observed) map[string]string {
	running := map[string]string{}
	for _, a := range agents {
		if o := observed[a.Name]; o.Held && !o.Dead {
			running[a.Name] = string(o.State)
		}
	}
	return running
}

// Nudges is a watch's own memory across its rounds: the count of held notes
// each idle agent was last nudged for, so a hook that never takes them is not
// written to every round. It lives as long as the watch, never the process,
// which may run another watch of a project of the same name after it.
type Nudges map[string]int

// End ends a worker's round: its turn goes first (release), and then the
// notes a send left while the round held it are handed to the hooks of the
// running agents (Running), outside any turn. withYou names why an agent
// is with a person now, "" when it is not; each nudge is said through say.
func (n Nudges) End(release func(), d paths.Dirs, project string, running map[string]string, withYou func(string) string, say Say) {
	release()
	for _, line := range nudgeIdle(d, project, running, n, withYou) {
		say("%s", line)
	}
}

// Outside is what a watch step reaches outside the machine's files: the
// operator's channel, and the record of the CI waits.
type Outside struct {
	Notifier spec.Notifier
	Waits    spec.WaitRecord
	// Events is given each line a round's notices record, as well as the spool;
	// nil gives it none.
	Events spec.EngineEvents
}

// Watch is a round's watch step: each finding told to its lead and, past
// its threshold, to the operator through to.Notifier, once per episode, so
// a long wait is not told again each round.
func Watch(ctx context.Context, d paths.Dirs, project string, findings []watch.Finding, to Outside, now time.Time) ([]watch.Sent, error) {
	return watch.Round(ctx, project, findings, watch.Delivering(ctx, to.Events, watch.Deps{Now: func() time.Time { return now }, Notifier: to.Notifier, Dirs: d, Waits: to.Waits}))
}
