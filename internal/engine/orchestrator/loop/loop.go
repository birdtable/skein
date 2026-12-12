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

	"github.com/birdtable/skein/internal/formation"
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
// written to every round. It lives as long as its watch, never the process,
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
	Notify  *formation.Notify
	// Unattended says whether nobody watches now, and the notice kinds a
	// person is still sent if so (lifecycle.Unattended); nil is attended.
	Unattended func(context.Context) (bool, []string)
	// Holds are the ids of the phase file's push holds in force, false
	// where they could not be read (lifecycle.LiveHolds), and Refusals the
	// round's events, among them the gate's refusals under a hold: each
	// agent a hold refused is told once it lifts. nil reads none.
	Holds    func(context.Context) ([]string, bool)
	Refusals []spec.SpoolEvent
}

// Watch is a round's watch step: each finding told to its lead and its
// senders and, where to.Notify routes it, to a person, once per episode as
// to.Notices remember, so a long wait is not told again each round.
func Watch(ctx context.Context, d paths.Dirs, project string, findings []watch.Finding, to Outside, now time.Time) ([]watch.Sent, error) {
	deps := watch.Deps{Now: func() time.Time { return now }, Notifier: to.Notifier, Dirs: d, Waits: to.Waits, Notices: to.Notices, Notify: to.Notify}
	if to.Unattended != nil {
		deps.Unattended, deps.Tell = to.Unattended(ctx)
	}
	if to.Holds != nil && watch.AnyHoldRefused(to.Refusals) {
		if live, ok := to.Holds(ctx); ok {
			findings = append(findings, watch.HoldsLifted(to.Refusals, live)...)
		}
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
