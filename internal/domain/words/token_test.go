package words

import (
	"regexp"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
)

// A failure's last line is "reason: <token> · retry: safe|no|after N s",
// and the seven causes the design names say the retry it gives them:
// a start that did not take and an Engine slow to answer are safe to run
// again, the rest are not.
//
// What it costs when this fails: a script that branches on the line reads
// another shape, or runs again what a retry cannot help.
func TestEveryFailureEndsOnItsReasonLine(t *testing.T) {
	t.Parallel()
	want := map[reasons.Token]string{
		reasons.CauseStartFailed:  "reason: start_failed · retry: safe",
		reasons.CauseQueued:       "reason: queued · retry: no",
		reasons.CauseUnsavedWork:  "reason: unsaved_work · retry: no",
		reasons.CauseNoName:       "reason: no_name · retry: no",
		reasons.CauseEngineDown:   "reason: engine_down · retry: no",
		reasons.CauseEngineSlow:   "reason: engine_slow · retry: safe",
		reasons.CauseDoorMismatch: "reason: door_mismatch · retry: no",
		reasons.CauseBusy:         "reason: busy · retry: safe",
		reasons.CauseUsage:        "reason: usage · retry: no",
	}
	for tok, line := range want {
		if got := ReasonLineOf(tok); got != line {
			t.Errorf("ReasonLineOf(%s) = %q, want %q", tok, got, line)
		}
	}
	if got := ReasonLine(reasons.CauseBusy, RetryAfter(60)); got != "reason: busy · retry: after 60 s" {
		t.Errorf("a retry after 60 s says %q", got)
	}
	if got := RetryAfter(0).String(); got != "no" {
		t.Errorf("a retry after 0 s says %q, want no", got)
	}
}

// The set is one, for the CLI and the hook: every token is a word a script
// matches (lower case, underscores), none is also a guard's Code, and each
// Code is a token too, as a guard's refusal names it.
//
// What it costs when this fails: two faces of skein name one cause two
// ways, or a token reads as a guard's decision it is not.
func TestTokensAreOneSet(t *testing.T) {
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
	for code := range reasons.Codes() {
		if !Known(reasons.Token(code)) {
			t.Errorf("the guard's Code %q is not a token", code)
		}
		if r := RetryOf(reasons.Token(code)); r != RetryNo {
			t.Errorf("the guard's Code %q retries %s, want no", code, r)
		}
	}
	if Known("engine_gone") {
		t.Error("a token off the set is Known")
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
		switch {
		case k.Code == 0 && tok != "":
			t.Errorf("%s ends 0 and falls back on %q", k.Name, tok)
		case k.Code != 0 && !Known(tok):
			t.Errorf("%s ends %d and falls back on %q, off the set", k.Name, k.Code, tok)
		}
	}
}
