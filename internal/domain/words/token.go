package words

// A run's last line on a failure: its reason's token, from kernel/reasons'
// one set, and whether running the same command again can help.

import (
	"fmt"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/ending"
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
// CLI and the hook say. A start that did not take and an Engine slow to
// answer are safe to run again, and so is a run another run held; the rest
// are not.
func Tokens() map[reasons.Token]Retry {
	return map[reasons.Token]Retry{
		reasons.CauseStartFailed:  RetrySafe,
		reasons.CauseQueued:       RetryNo,
		reasons.CauseUnsavedWork:  RetryNo,
		reasons.CauseNoName:       RetryNo,
		reasons.CauseEngineDown:   RetryNo,
		reasons.CauseEngineSlow:   RetrySafe,
		reasons.CauseDoorMismatch: RetryNo,
		reasons.CauseFailed:       RetryNo,
		reasons.CauseUsage:        RetryNo,
		reasons.CauseBusy:         RetrySafe,
		reasons.CauseNotReady:     RetryNo,
		reasons.CauseRefused:      RetryNo,
		reasons.CauseDeclined:     RetryNo,
	}
}

// Known is whether t is one of the set: a token of Tokens, or a guard's
// reason code, which a refusal it gave names as its token.
func Known(t reasons.Token) bool {
	if _, ok := Tokens()[t]; ok {
		return true
	}
	_, ok := reasons.Codes()[string(t)]
	return ok
}

// RetryOf is t's retry: no for a guard's code, whose hold a retry does not
// lift, and for a token off the set.
func RetryOf(t reasons.Token) Retry { return Tokens()[t] }

// ForKind is the token a failure of an ending's kind falls back on, and ""
// for a kind that is no failure: done, needs you, stopped at.
func ForKind(kind string) reasons.Token {
	switch kind {
	case ending.Failed:
		return reasons.CauseFailed
	case ending.Usage:
		return reasons.CauseUsage
	case ending.Busy:
		return reasons.CauseBusy
	case ending.NotReady:
		return reasons.CauseNotReady
	case ending.Refused:
		return reasons.CauseRefused
	case ending.Declined:
		return reasons.CauseDeclined
	}
	return ""
}

// TokenMeaning is what t says of a run, in docs/exit-codes.md's words, or ""
// for a token off Tokens.
func TokenMeaning(t reasons.Token) string {
	switch t {
	case reasons.CauseStartFailed:
		return "a start was tried and did not take, and nothing changed for the agent"
	case reasons.CauseQueued:
		return "a guard held the start, and it starts by itself as room frees: exit 0"
	case reasons.CauseUnsavedWork:
		return "the stop was refused: the agent's work is not committed or not pushed (R3)"
	case reasons.CauseNoName:
		return "no agent was named, or the name was empty"
	case reasons.CauseEngineDown:
		return "skein's Engine is not running, and a person starts it"
	case reasons.CauseEngineSlow:
		return "skein's Engine runs and did not answer in time"
	case reasons.CauseDoorMismatch:
		return "skein and its Engine are of two releases, and a person restarts the Engine"
	case reasons.CauseFailed, reasons.CauseUsage, reasons.CauseBusy, reasons.CauseNotReady, reasons.CauseRefused, reasons.CauseDeclined:
		for _, k := range ending.Kinds() {
			if k.Code != 0 && ForKind(k.Name) == t {
				return fmt.Sprintf("exit %d, %s, where no step named the cause", k.Code, k.Word)
			}
		}
	}
	return ""
}

// ReasonLine is a run's last line for t with its retry r:
// "reason: start_failed · retry: safe".
func ReasonLine(t reasons.Token, r Retry) string {
	return "reason: " + string(t) + " · retry: " + r.String()
}

// ReasonLineOf is ReasonLine for t with its own retry.
func ReasonLineOf(t reasons.Token) string { return ReasonLine(t, RetryOf(t)) }
