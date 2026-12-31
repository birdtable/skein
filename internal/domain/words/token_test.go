package words

import (
	"regexp"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
)

// A failure's last line is "reason: <token> · retry: safe|no|after N s",
// and each token says the retry it gives: what may come out another way by
// itself is safe to run again, the rest wait on a person or on a command of
// another form.
//
// What it costs when this fails: a script that branches on the line reads
// another shape, or runs again what a retry cannot help.
func TestEveryFailureEndsOnItsReasonLine(t *testing.T) {
	t.Parallel()
	want := map[reasons.Token]string{
		reasons.CauseStartFailed:   "reason: start_failed · retry: safe",
		reasons.CauseQueued:        "reason: queued · retry: no",
		reasons.CauseUnsavedWork:   "reason: unsaved_work · retry: no",
		reasons.CauseNoName:        "reason: no_name · retry: no",
		reasons.CauseRenamed:       "reason: renamed · retry: no",
		reasons.CauseNeedsYes:      "reason: needs_yes · retry: no",
		reasons.CauseAgentsRunning: "reason: agents_running · retry: no",
		reasons.CauseNotIdle:       "reason: not_idle · retry: safe",
		reasons.CauseFleetMoved:    "reason: fleet_moved · retry: safe",

		reasons.CauseDatabaseDown:     "reason: database_down · retry: no",
		reasons.CauseEngineDown:       "reason: engine_down · retry: no",
		reasons.CauseEngineRested:     "reason: engine_rested · retry: no",
		reasons.CauseEngineSlow:       "reason: engine_slow · retry: safe",
		reasons.CauseEngineFailed:     "reason: engine_failed · retry: safe",
		reasons.CauseEngineRestarting: "reason: engine_restarting · retry: safe",
		reasons.CauseEngineUnread:     "reason: engine_unread · retry: safe",
		reasons.CauseDoorMismatch:     "reason: door_mismatch · retry: no",
		reasons.CauseNotSetUp:         "reason: not_set_up · retry: no",
		reasons.CauseEventUnread:      "reason: event_unread · retry: no",

		reasons.CauseFailed:   "reason: failed · retry: no",
		reasons.CauseUsage:    "reason: usage · retry: no",
		reasons.CauseBusy:     "reason: busy · retry: safe",
		reasons.CauseNotReady: "reason: not_ready · retry: no",
		reasons.CauseRefused:  "reason: refused · retry: no",
		reasons.CauseDeclined: "reason: declined · retry: no",
	}
	said := Tokens()
	if len(want) != len(said) {
		t.Errorf("the set has %d tokens and the test names %d", len(said), len(want))
	}
	for tok, line := range want {
		if got := ReasonLineOf(tok); got != line {
			t.Errorf("ReasonLineOf(%s) = %q, want %q", tok, got, line)
		}
		if said[tok].Meaning == "" {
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

// Every token is one word a script matches, lower case with underscores, and
// none is also a guard's Code.
//
// What it costs when this fails: a token reads as a guard's decision it is
// not, or a script's match on one word misses it.
func TestTokensAreOneWordEach(t *testing.T) {
	t.Parallel()
	word := regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)
	for tok := range Tokens() {
		if !word.MatchString(string(tok)) {
			t.Errorf("token %q is not one lower-case word", tok)
		}
		if _, ok := reasons.Codes()[string(tok)]; ok {
			t.Errorf("token %q is also a guard's Code", tok)
		}
	}
}

// Each kind of ending that is a failure falls back on a token of its own,
// and the three that got somewhere on none.
//
// What it costs when this fails: a failure whose cause no step named ends
// without its last line, or a done run says a reason.
func TestEveryFailingKindHasAToken(t *testing.T) {
	t.Parallel()
	for _, k := range ending.Kinds() {
		tok := ForKind(k.Name)
		_, known := Tokens()[tok]
		switch {
		case k.Code == 0 && tok != "":
			t.Errorf("%s ends 0 and falls back on %q", k.Name, tok)
		case k.Code != 0 && !known:
			t.Errorf("%s ends %d and falls back on %q, off the set", k.Name, k.Code, tok)
		}
	}
}
