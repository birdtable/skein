package ui

import (
	"os"
	"strings"
	"testing"
)

// The two words that mean "there is more" carry the line to type, and every
// word maps to the exit code its meaning implies.
//
// What it costs when this fails: `stopped at` with no way to continue, which
// is the regression the closed set of words exists to prevent.
func TestEachEndingSaysItsWordLastAndHowToGoOn(t *testing.T) {
	for _, tc := range []struct {
		e    Ending
		word string
		next string
		code int
	}{
		{Done("ready"), "done", "", 0},
		{NeedsYou("updates are waiting", "skein update"), "needs you", "skein update", 0},
		{StoppedAt("cut short", "skein fleet stop --apply"), "stopped at", "skein fleet stop --apply", 0},
		{Refused("not Debian"), "refused", "", 1},
		{Failed("the step did not work"), "failed", "", 1},
	} {
		Ended.Store(nil)
		plainStreams(t)
		var code int
		out := capture(t, &os.Stdout, func() { code = End(tc.e) })
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if !strings.Contains(out, tc.word) || code != tc.code {
			t.Errorf("%s: exit %d, printed %q", tc.word, code, out)
		}
		if tc.next != "" && !strings.Contains(lines[len(lines)-1], tc.next) {
			t.Errorf("%s: the line to type is not the last line: %q", tc.word, out)
		}
		if e := Ended.Load(); e == nil || e.Word() != tc.word {
			t.Errorf("%s: the run log would not know this run's word", tc.word)
		}
	}
}

// An ending straight after the banner, or after any empty line, keeps one
// empty line above it, not two.
//
// What it costs when this fails: `skein agent stop` with nothing named prints its
// refusal two lines below the banner, where every other screen has one.
func TestAGapAfterAGapIsOneLine(t *testing.T) {
	plainStreams(t)
	out := capture(t, &os.Stdout, func() {
		current().Log("")
		Refused("say which session").Print()
	})
	if strings.HasPrefix(out, "\n\n") || !strings.HasPrefix(out, "\n  refused") {
		t.Errorf("after an empty line, the ending printed %q", out)
	}
	out = capture(t, &os.Stdout, func() {
		current().Log("a row")
		Done("nothing runs").Print()
	})
	if !strings.HasPrefix(out, "a row\n\n  done") {
		t.Errorf("after a row, the ending printed %q", out)
	}
}
