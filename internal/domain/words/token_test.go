package words

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

// A refusal's last line is "reason: <token> · retry: safe|no|after N s",
// and each cause says the retry it gives: an Engine slow to answer, or one
// whose lock could not be read, is safe to ask again, the rest wait on a
// person.
//
// What it costs when this fails: a script that branches on the line reads
// another shape, or runs again what a retry cannot help.
func TestEveryRefusalEndsOnItsReasonLine(t *testing.T) {
	t.Parallel()
	want := map[reasons.Token]string{
		reasons.CauseEngineDown:       "reason: engine_down · retry: no",
		reasons.CauseEngineRested:     "reason: engine_rested · retry: no",
		reasons.CauseEngineSlow:       "reason: engine_slow · retry: safe",
		reasons.CauseEngineRestarting: "reason: engine_restarting · retry: safe",
		reasons.CauseEngineUnread:     "reason: engine_unread · retry: safe",
		reasons.CauseDoorMismatch:     "reason: door_mismatch · retry: no",
		reasons.CauseNotSetUp:         "reason: not_set_up · retry: no",
		reasons.CauseEventUnread:      "reason: event_unread · retry: no",
	}
	if len(want) != len(Tokens()) {
		t.Errorf("the set has %d tokens and the test names %d", len(Tokens()), len(want))
	}
	for tok, line := range want {
		if got := ReasonLineOf(tok); got != line {
			t.Errorf("ReasonLineOf(%s) = %q, want %q", tok, got, line)
		}
		if TokenMeaning(tok) == "" {
			t.Errorf("%s has no meaning", tok)
		}
	}
	if got := ReasonLine(reasons.CauseEngineSlow, RetryAfter(60)); got != "reason: engine_slow · retry: after 60 s" {
		t.Errorf("a retry after 60 s says %q", got)
	}
	if got := RetryAfter(0).String(); got != "no" {
		t.Errorf("a retry after 0 s says %q, want no", got)
	}
}
