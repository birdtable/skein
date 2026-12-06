package guard

// When an account's reading calls for a drain (G-303): the
// account guard reads the accounts only at a start, so an agent whose
// account crosses the reserve mid-ticket runs into the limit instead of
// standing down while it can still commit and push. DrainDue is the pure
// rule a watcher asks with each new reading: due a margin before the
// reserve, so the stand-down has room to finish.
//
// It never fires on what was not read (R5): an account its reader could not
// read, or a window of it that was not read, is unread, never under the
// reserve and never over it. A class with no reader, a reading of no limit
// (Quota.None), has nothing to drain for. And an agent already standing
// down, or not running, or whose state is unknown, is not asked again.

import (
	"fmt"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Drain is DrainDue's answer: whether the agent should be asked to stand
// down now, and why, or why not.
type Drain struct {
	Due    bool
	Reason string
}

// DrainDue is whether reading, an agent's account as its reader last read
// it, calls for the agent, in state agent, to stand down: a window read at
// or past reserve less margin, both in percent of the window (machine.toml
// [guards] account_reserve, 95 by default), while the agent is running and
// not already standing down. A reading with a window unread is not due,
// and says which; so is one with no limit, and one whose reserve and
// margin leave no point to drain at.
func DrainDue(reading spec.Quota, reserve, margin float64, agent contract.State) Drain {
	switch {
	case agent == contract.StandingDown:
		return Drain{Reason: "already standing down"}
	case !agent.Running():
		return Drain{Reason: fmt.Sprintf("the agent is %s, not running", agent)}
	case reading.Unread != "":
		return Drain{Reason: "the account was not read: " + reading.Unread}
	case reading.None:
		return Drain{Reason: "the account's class has no limit to read"}
	case reserve <= 0 || reserve > 100 || margin < 0 || margin >= reserve:
		return Drain{Reason: fmt.Sprintf("a reserve of %g%% less a margin of %g%% is no point to drain at", reserve, margin)}
	}
	windows := []struct {
		name string
		w    spec.Window
	}{{"5-hour", reading.FiveHour}, {"7-day", reading.SevenDay}}
	if reading.NoSession {
		windows = windows[1:] // an account with no five-hour window
	}
	at := reserve - margin
	for _, w := range windows {
		if !w.w.Read {
			return Drain{Reason: fmt.Sprintf("the %s window was not read", w.name)}
		}
	}
	for _, w := range windows {
		if w.w.Pct >= at {
			return Drain{Due: true, Reason: fmt.Sprintf("%s window at %.0f%%, within %g%% of the %g%% reserve: stand down while there is room to commit and push", w.name, w.w.Pct, margin, reserve)}
		}
	}
	return Drain{Reason: fmt.Sprintf("every window under %g%%", at)}
}
