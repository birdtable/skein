package watch

import (
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// StallWhy is the why of an agent's stall coming due, after its name.
const StallWhy = "reaches stall_after with no event"

// Clocks is when each of a's findings comes due with nothing else
// happening: its stall or silence (StallDue), its missing first hook event
// (hookDue), its wait on a person reaching the operator past th.WaitAfter, its
// held notes told past th.HeldAfter, its session found deaf (Deaf), and
// skein's continue after its account's limit or a turn the API failed. One
// already due is none: Assess has found it.
func Clocks(a Agent, events []spec.SpoolEvent, now time.Time, th Thresholds) []spec.Clocked {
	cont, contWhy := continueDue(a, events, now, th)
	_, deaf := deafDue(a, events, now)
	var hook time.Time
	if a.State.Running() && !a.EventsUnread && eventsOf(a, events).last() == nil {
		hook = hookDue(a)
	}
	return ahead(now, []spec.Clocked{
		{Agent: a.Name, Rule: spec.ClockSilence, At: StallDue(a, events, now, th), Why: a.Name + " " + StallWhy},
		{Agent: a.Name, Rule: spec.ClockSilence, Ref: "hook", At: hook, Why: a.Name + " has had the time a start takes and reported no hook event"},
		{Agent: a.Name, Rule: spec.ClockWait, At: waitDue(a, events, th), Why: a.Name + " has waited on a person for wait_after"},
		{Agent: a.Name, Rule: spec.ClockNote, At: heldDue(a, th), Why: a.Name + " has held a note for held_after"},
		{Agent: a.Name, Rule: spec.ClockNote, Ref: "deaf", At: deaf, Why: a.Name + "'s session has reported no note for a minute"},
		{Agent: a.Name, Rule: spec.ClockContinue, At: cont, Why: a.Name + " " + contWhy},
	})
}

// IdleClocks is when a, idle at its prompt, comes to quiet, the read of its
// folder for work no remote has (Quiet), and to notice, its lead's word that
// it idles (AssessIdle, AssessLead): 0 for none.
func IdleClocks(a Agent, quiet, notice time.Duration, now time.Time) []spec.Clocked {
	if a.State != contract.Idle || a.IdleSince.IsZero() {
		return nil
	}
	var out []spec.Clocked
	if quiet > 0 {
		out = append(out, spec.Clocked{Agent: a.Name, Rule: spec.ClockQuiet, Ref: "quiet_after", At: a.IdleSince.Add(quiet), Why: a.Name + " has idled for quiet_after"})
	}
	if notice > 0 && a.Parent != "" && a.Parent != formation.Operator {
		out = append(out, spec.Clocked{Agent: a.Name, Rule: spec.ClockQuiet, Ref: "idle_notice_after", At: a.IdleSince.Add(notice), Why: a.Name + " has idled for idle_notice_after"})
	}
	return ahead(now, out)
}

// ahead is those of clocks that come after now.
func ahead(now time.Time, clocks []spec.Clocked) []spec.Clocked {
	out := clocks[:0]
	for _, c := range clocks {
		if c.At.After(now) {
			out = append(out, c)
		}
	}
	return out
}
