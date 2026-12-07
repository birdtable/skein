// Package loop is a fleet's round: the project's round lock, taken while a
// round plans and applies, the round's end, which hands the notes a send left
// to their agents' hooks, and its watch step, which tells the stalls and
// waits it found. It is a package of its own so that every program that runs
// a round imports the same steps. What a round plans and applies is read by
// the command that runs it and handed in as plain values.
package loop

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/watch"
)

// Say prints one line of a round: the command's info line or its warning.
type Say func(format string, a ...any)

// lockFile is the project's round lock in skein's state folder.
func lockFile(d paths.Dirs, project string) (string, error) {
	if d.State == "" {
		return "", errors.New("skein's state folder is not known")
	}
	return filepath.Join(d.State, project, "round.lock"), nil
}

// Lock holds the project's round lock while a round plans and applies, so a
// watch's round and a person's apply take turns, a wait said through say.
// nil when it could not be taken, said through warn, and the apply goes on
// alone.
func Lock(ctx context.Context, d paths.Dirs, project string, say, warn Say) *plan.WatchLock {
	path, err := lockFile(d, project)
	if err == nil {
		var l *plan.WatchLock
		if l, err = plan.LockRoundSaying(ctx, path, project, say); err == nil {
			return l
		}
	}
	warn("could not take %s's round lock, so a running watch may plan the same start: %v", project, err)
	return nil
}

// Within is the round lock if it frees within wait, else false and who
// holds it. A lock that can't be taken at all is said through warn and the
// caller goes on as if it held it.
func Within(ctx context.Context, d paths.Dirs, project string, wait time.Duration, warn Say) (*plan.WatchLock, plan.Rounding, bool) {
	path, err := lockFile(d, project)
	if err == nil {
		l, by, ok, lerr := plan.LockRoundWithin(ctx, path, wait)
		if lerr == nil {
			return l, by, ok
		}
		err = lerr
	}
	warn("could not take %s's round lock, so a running watch may plan the same start: %v", project, err)
	return nil, plan.Rounding{}, true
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

// End ends a watch's round: the lock goes first, and then the notes a send
// left while the round held it are handed to the hooks of the running
// agents (Running), with no lock taken for that. withYou names why an agent
// is with a person now, "" when it is not; each nudge is said through say.
func (n Nudges) End(round interface{ Release() error }, d paths.Dirs, project string, running map[string]string, withYou func(string) string, say Say) {
	_ = round.Release() //nolint:errcheck // the lock goes with the process anyway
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
}

// Watch is a round's watch step: each finding told to its lead and its
// senders and, where to.Notify routes it, to a person, once per episode as
// to.Notices remember, so a long wait is not told again each round.
func Watch(ctx context.Context, d paths.Dirs, project string, findings []watch.Finding, to Outside, now time.Time) ([]watch.Sent, error) {
	deps := watch.Deps{Now: func() time.Time { return now }, Notifier: to.Notifier, Dirs: d, Waits: to.Waits, Notices: to.Notices, Notify: to.Notify}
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
		warn("the watch's stall and wait round: %s; a later round tells what this one could not", now)
		return
	}
	info("the watch's stall and wait round tells again")
}
