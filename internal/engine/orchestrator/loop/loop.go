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

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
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
		release, err := step.Hold(ctx, func() { <-turn })
		return release, err == nil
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
// written to every round. It lives as long as its watch, never the process,
// which may run another watch of a project of the same name after it.
type Nudges map[string]int

// Idle is whose held notes a round's end hands to their hooks: Project's
// agents that run (Running). WithYou names why an agent is with a person
// now, "" when it is not.
type Idle struct {
	Dirs    paths.Dirs
	Project string
	Running map[string]string
	WithYou func(agent string) string
}

// End ends a worker's round: its turn goes first (release), and then the
// notes a send left while the round held it are handed to the hooks of the
// running agents, outside any turn. Each nudge is said through say.
func (n Nudges) End(ctx context.Context, release func(), of Idle, say Say) {
	release()
	for _, line := range nudgeIdle(ctx, of.Dirs, of.Project, of.Running, n, of.WithYou) {
		say("%s", line)
	}
}

// Outside is what a watch step reaches outside the machine's files: the
// operator's channel, the record of the CI waits, the fleet's notices,
// which skein-engine keeps, and the roster's [notify], which routes a
// finding to a person.
type Outside struct {
	Notifier spec.Notifier
	Waits    spec.WaitRecord
	// Events is given each line a round's notices record, as well as the spool;
	// nil gives it none.
	Events spec.EngineEvents
	// Notices are the fleet's notice rows, which skein-engine keeps: who
	// was told what. Notify is the roster's [notify], which routes a
	// finding to a person.
	Notices spec.Notices
	Notify  *roster.Notify
	// Unattended says whether nobody watches now, and the notice kinds a
	// person is still sent if so (lifecycle.Unattended); nil is attended.
	Unattended func(context.Context) (bool, []string)
	// Only is a round that read nothing but its findings (watch.Deps.Only).
	Only bool
	// ContextUnread is the agents whose context the round did not read
	// (watch.Deps.ContextUnread).
	ContextUnread map[string]bool
	// QuietUnread is the agents whose folder the round left unread
	// (watch.Deps.QuietUnread).
	QuietUnread map[string]bool
}

// Watch is a round's watch step: each finding told to its lead and its
// senders and, where to.Notify routes it, to a person, once per episode as
// to.Notices remember, so a long wait is not told again each round.
func Watch(ctx context.Context, d paths.Dirs, project string, findings []watch.Finding, to Outside, now time.Time) ([]watch.Sent, error) {
	deps := watch.Deps{Now: func() time.Time { return now }, Notifier: to.Notifier, Dirs: d, Waits: to.Waits, Notices: to.Notices, Notify: to.Notify, Only: to.Only, ContextUnread: to.ContextUnread, QuietUnread: to.QuietUnread}
	if to.Unattended != nil {
		deps.Unattended, deps.Tell = to.Unattended(ctx)
	}
	return watch.Round(ctx, project, findings, watch.Delivering(ctx, to.Events, deps))
}

// Untold is what a watch's rounds could not tell, said once while it lasts:
// with no engine a round tells nothing, and the next that reaches one tells
// what was missed.
type Untold struct{ last string }

// Say says err through warn when it is new, and through info that the
// rounds tell again once it is gone.
func (u *Untold) Say(err error, warn, info Say) {
	now := ""
	if err != nil {
		now = err.Error()
	}
	if now == u.last {
		return
	}
	u.last = now
	if now != "" {
		warn("the stall and wait round: %s; a later round tells what this one could not", now)
		return
	}
	info("the stall and wait round tells again")
}
