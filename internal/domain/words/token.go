package words

// A run's last line on a failure: its reason's token, from kernel/reasons'
// one set, and whether running the same command again can help.

import (
	"strconv"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

// A Retry is whether running the same command again can help: safe, no, or
// after a number of seconds skein knows, which is the Retry's value.
type Retry int

// The two retries with no wait.
const (
	RetrySafe Retry = -1
	RetryNo   Retry = 0
)

// RetryAfter is a retry that helps after s seconds; RetryNo for s under 1.
func RetryAfter(s int) Retry { return Retry(max(s, 0)) }

// String is the retry as the reason line says it: "safe", "no" or
// "after N s".
func (r Retry) String() string {
	switch {
	case r > 0:
		return "after " + strconv.Itoa(int(r)) + " s"
	case r == RetrySafe:
		return "safe"
	}
	return "no"
}

// Tokens is every token of kernel/reasons with its retry: the one set the
// CLI and the hook say. An Engine slow to answer, restarting, or one whose
// lock could not be read, is safe to ask again; the rest wait on a person.
func Tokens() map[reasons.Token]Retry {
	return map[reasons.Token]Retry{
		reasons.CauseEngineDown:       RetryNo,
		reasons.CauseEngineRested:     RetryNo,
		reasons.CauseEngineSlow:       RetrySafe,
		reasons.CauseEngineRestarting: RetrySafe,
		reasons.CauseEngineUnread:     RetrySafe,
		reasons.CauseDoorMismatch:     RetryNo,
		reasons.CauseNotSetUp:         RetryNo,
		reasons.CauseEventUnread:      RetryNo,
	}
}

// RetryOf is t's retry: no for a token off the set.
func RetryOf(t reasons.Token) Retry { return Tokens()[t] }

// TokenMeaning is what t says of a run, or "" for a token off Tokens.
func TokenMeaning(t reasons.Token) string {
	switch t {
	case reasons.CauseEngineDown:
		return "skein's Engine is not running, and a person starts it"
	case reasons.CauseEngineRested:
		return "skein's Engine stopped by itself since nothing needed it, and a person starts it"
	case reasons.CauseEngineSlow:
		return "skein's Engine runs and did not answer in time"
	case reasons.CauseEngineRestarting:
		return "skein's Engine is restarting and did not answer in the wait, and nothing needs starting"
	case reasons.CauseEngineUnread:
		return "skein's Engine did not answer, and whether it runs could not be read"
	case reasons.CauseDoorMismatch:
		return "skein and its Engine are of two releases, and a person restarts the Engine"
	case reasons.CauseNotSetUp:
		return "skein's Engine keeps no database for the fleet on this machine"
	case reasons.CauseEventUnread:
		return "the runtime's event could not be read, so nothing was asked"
	}
	return ""
}

// ReasonLine is a run's last line for t with its retry r:
// "reason: engine_slow · retry: safe".
func ReasonLine(t reasons.Token, r Retry) string {
	return "reason: " + string(t) + " · retry: " + r.String()
}

// ReasonLineOf is ReasonLine for t with its own retry.
func ReasonLineOf(t reasons.Token) string { return ReasonLine(t, RetryOf(t)) }
