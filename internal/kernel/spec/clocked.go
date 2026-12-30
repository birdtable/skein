package spec

import "time"

// The rules that wait for time: each has a clock that starts at a known
// event and a length from the configuration.
const (
	ClockPark         = "park"          // idle long enough to park for a start that waits on room
	ClockStandDown    = "stand_down"    // idle for its idle_timeout
	ClockRestart      = "restart"       // down with live work for restart_after
	ClockRestartGap   = "restart_gap"   // its restart gap ends
	ClockAccountReset = "account_reset" // the limit that holds its start resets
	ClockContinue     = "continue"      // its turn, limited or failed, is continued
	ClockNote         = "note"          // a note not taken for held_after
	ClockUntaken      = "untaken"       // a note its hook was nudged for is still held
	ClockSilence      = "silence"       // stalled or silent for stall_after
	ClockWait         = "wait"          // waiting on a person for wait_after
	ClockQuiet        = "quiet"         // idle for quiet_after or idle_notice_after
	ClockUpkeep       = "upkeep"        // the machine's prune or the chain's anchor
	ClockFocus        = "focus"         // the operator's focus on it lapses
	ClockAudit        = "audit"         // the fleet is read against what its events said
	ClockRetry        = "retry"         // a round for it read nothing: it is made again
	ClockSilenceRead  = "silence_read"  // working, and not heard for silence_read: it is read
)

// ClockedRules is every clocked rule.
func ClockedRules() []string {
	return []string{ClockPark, ClockStandDown, ClockRestart, ClockRestartGap, ClockAccountReset, ClockContinue,
		ClockNote, ClockUntaken, ClockSilence, ClockWait, ClockQuiet, ClockUpkeep, ClockFocus, ClockAudit, ClockRetry, ClockSilenceRead}
}

// A Clocked is the time At a clocked rule comes due for Agent, "" for no
// one agent, with nothing else happening. Ref tells two of one agent and
// rule apart, and Why is the words of what came due.
type Clocked struct {
	Agent string
	Rule  string
	Ref   string
	At    time.Time
	Why   string
}
