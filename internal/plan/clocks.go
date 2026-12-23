package plan

import (
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Clocks is every time p changes on its own, each with its agent and rule:
// a held start's lift, and what a rule on a clock left in p.
func (p Plan) Clocks() []spec.Clocked {
	var out []spec.Clocked
	for _, a := range p.Actions {
		if a.Until != nil {
			out = append(out, spec.Clocked{Agent: a.Agent, Rule: spec.ClockAccountReset, At: *a.Until, Why: heldLifts})
		}
	}
	for _, d := range p.due {
		out = append(out, spec.Clocked{Agent: d.Agent, Rule: d.Rule, At: d.At, Why: d.Why})
	}
	return out
}

// heldLifts is the why of a held start's lift.
const heldLifts = "a held start's limit reset"

// focusesDue keeps in p when the operator's focus on each agent lapses, which
// lets go what it held: its notes, its park, its stand-down.
func focusesDue(p *Plan, w World, now time.Time) {
	for _, a := range w.Agents {
		if a.WithYou != "" && a.WithYouUntil.After(now) {
			p.due = append(p.due, Due{Agent: a.Name, Rule: spec.ClockFocus, At: a.WithYouUntil, Why: "the focus on " + a.Name + " lapses"})
		}
	}
}

// idleFrom is when o's idle clock starts: as its session went idle, or as its last
// skein job let its slot go where that is later, since a seat that waits for its own job
// is not idle. Zero where the idle start is.
func (o Observed) idleFrom() time.Time {
	if !o.IdleSince.IsZero() && o.JobEnded.After(o.IdleSince) {
		return o.JobEnded
	}
	return o.IdleSince
}

// sleepAt is when a comes to its idle_timeout, and false where no clock
// stands it down (sleepy).
func sleepAt(a Agent, o Observed) (time.Time, bool) {
	limit, ok := formation.ParseDuration(a.Effective.IdleTimeout)
	if !ok || a.Adopted || a.Instance || a.Named || o.State != statecontract.Idle || o.IdleSince.IsZero() || o.StoodDownRefused || o.Limited {
		return time.Time{}, false
	}
	return o.idleFrom().Add(limit), true
}

// sleepsDue keeps in p when each agent left running at its prompt comes to
// its idle_timeout. One kept up whatever its idle time has none.
func sleepsDue(p *Plan, w World, byName map[string]Agent, now time.Time) {
	live := lives(p, w, byName)
	for _, act := range p.Actions {
		a, o := byName[act.Agent], w.Observed[act.Agent]
		if act.Do != Leave || !o.Held || o.Dead || a.Asleep || kept(a, o, live) != "" {
			continue
		}
		if at, ok := sleepAt(a, o); ok && at.After(now) {
			p.due = append(p.due, Due{Agent: a.Name, Rule: spec.ClockStandDown, At: at, Why: a.Name + " reaches its idle_timeout"})
		}
	}
}
