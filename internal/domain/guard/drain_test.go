package guard

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A reading over the reserve, less the margin, with a busy agent is due,
// naming the window; an unread reading, in either window, is not, and nor is
// a standing-down agent, one not running or unknown, or a class with no
// reader (R5, G-303).
//
// What it costs when this fails: an agent is asked to stand down on a
// reading nobody took, asked twice while it already stands down, or runs
// into its limit mid-ticket with nothing pushed.
func TestDrainDue(t *testing.T) {
	t.Parallel()
	read := func(five, seven float64) spec.Quota {
		return spec.Quota{FiveHour: spec.Window{Read: true, Pct: five}, SevenDay: spec.Window{Read: true, Pct: seven}}
	}
	unreadFive := read(0, 40)
	unreadFive.FiveHour = spec.Window{Pct: 99}
	unreadSeven := read(40, 0)
	unreadSeven.SevenDay = spec.Window{Pct: 99}
	noSession := spec.Quota{NoSession: true, SevenDay: spec.Window{Read: true, Pct: 92}}
	for _, c := range []struct {
		name    string
		reading spec.Quota
		agent   contract.State
		due     bool
		why     string
	}{
		{"the 5-hour window over, busy", read(93, 40), contract.Working, true, "5-hour window at 93%"},
		{"the 7-day window over, idle", read(10, 91), contract.Idle, true, "7-day window at 91%"},
		{"waiting on you, over", read(95, 95), contract.WaitingOnYou, true, "5-hour window at 95%"},
		{"under the margin", read(89, 89), contract.Working, false, "every window under 90%"},
		{"the 5-hour window unread", unreadFive, contract.Working, false, "the 5-hour window was not read"},
		{"the 7-day window unread", unreadSeven, contract.Working, false, "the 7-day window was not read"},
		{"the account unread", spec.Quota{Unread: "cswap: exit status 1"}, contract.Working, false, "the account was not read: cswap: exit status 1"},
		{"standing down", read(99, 99), contract.StandingDown, false, "already standing down"},
		{"exited", read(99, 99), contract.Exited, false, "the agent is exited, not running"},
		{"unknown", read(99, 99), contract.Unknown, false, "the agent is unknown, not running"},
		{"a class with no reader", spec.Quota{None: true}, contract.Working, false, "the account's class has no limit to read"},
		{"no five-hour window, over", noSession, contract.Working, true, "7-day window at 92%"},
	} {
		got := DrainDue(c.reading, 95, 5, c.agent)
		if got.Due != c.due || !strings.HasPrefix(got.Reason, c.why) {
			t.Errorf("%s: %+v, want due %v and a reason starting %q", c.name, got, c.due, c.why)
		}
	}
	for _, c := range []struct{ reserve, margin float64 }{{0, 0}, {101, 5}, {95, -1}, {95, 95}} {
		if got := DrainDue(read(99, 99), c.reserve, c.margin, contract.Working); got.Due {
			t.Errorf("reserve %g, margin %g: due %+v from no point to drain at", c.reserve, c.margin, got)
		}
	}
}
