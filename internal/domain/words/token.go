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

// A TokenSays is what one token tells: whether the same command run again
// can help, and what it says of the run, in docs/exit-codes.md's words.
type TokenSays struct {
	Retry   Retry
	Meaning string
}

// Tokens is every token of kernel/reasons with what it says: the one set the
// CLI and the hook say. Safe to run again is what may come out another way
// by itself: a start that did not take, an agent that will be idle, a fleet
// that moved under the plan, a turn another run held, and an Engine slow to
// answer, restarting, whose call failed, or whose lock could not be read. The
// rest wait on a person, or on a command of another form.
func Tokens() map[reasons.Token]TokenSays {
	out := map[reasons.Token]TokenSays{
		reasons.CauseStartFailed:   {RetrySafe, "a start was tried and did not take"},
		reasons.CauseQueued:        {RetryNo, "a guard holds the start, and it waits its turn: the lines above say what for"},
		reasons.CauseUnsavedWork:   {RetryNo, "the agent's work is not committed or not pushed, or could not be read, so it was not stopped or removed (R3)"},
		reasons.CauseNoName:        {RetryNo, "the command needs an agent's name, and none was given"},
		reasons.CauseRenamed:       {RetryNo, "what was typed is gone, and the line above says what to type"},
		reasons.CauseNeedsYes:      {RetryNo, "the command asks before it acts, and there was no terminal to ask at and no yes given"},
		reasons.CauseAgentsRunning: {RetryNo, "an agent has to be stopped or paused first, and it still runs"},
		reasons.CauseNotIdle:       {RetrySafe, "the agent is not idle at its prompt, and only an idle one is paused"},
		reasons.CauseFleetMoved:    {RetrySafe, "the fleet moved since the plan was made, so nothing was applied"},

		reasons.CauseEngineDown:       {RetryNo, "skein's Engine is not running, and a person starts it"},
		reasons.CauseEngineRested:     {RetryNo, "skein's Engine stopped by itself since nothing needed it, and a person starts it"},
		reasons.CauseEngineSlow:       {RetrySafe, "skein's Engine runs and did not answer in time"},
		reasons.CauseEngineFailed:     {RetrySafe, "the call to skein's Engine failed, and the line above names the error"},
		reasons.CauseEngineRestarting: {RetrySafe, "skein's Engine is restarting and did not answer in the wait, and nothing needs starting"},
		reasons.CauseEngineUnread:     {RetrySafe, "skein's Engine did not answer, and whether it runs could not be read"},
		reasons.CauseDoorMismatch:     {RetryNo, "skein and its Engine are of two releases, and a person restarts the Engine"},
		reasons.CauseDatabaseDown:     {RetryNo, "skein-database is not running, and a person's command starts it"},
		reasons.CauseNotSetUp:         {RetryNo, "skein's Engine keeps no database for the fleet on this machine"},
		reasons.CauseEventUnread:      {RetryNo, "the runtime's event could not be read, so nothing was asked"},
	}
	for _, k := range ending.Kinds() {
		t := ForKind(k.Name)
		if t == "" {
			continue
		}
		r := RetryNo
		if k.Name == ending.Busy {
			r = RetrySafe
		}
		out[t] = TokenSays{r, fmt.Sprintf("exit %d, %s, where no step named the cause", k.Code, k.Word)}
	}
	return out
}

// RetryOf is t's retry: no for a token off the set.
func RetryOf(t reasons.Token) Retry { return Tokens()[t].Retry }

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

// ReasonLine is a run's last line for t with its retry r:
// "reason: engine_slow · retry: safe".
func ReasonLine(t reasons.Token, r Retry) string {
	return "reason: " + string(t) + " · retry: " + r.String()
}

// ReasonLineOf is ReasonLine for t with its own retry.
func ReasonLineOf(t reasons.Token) string { return ReasonLine(t, RetryOf(t)) }
