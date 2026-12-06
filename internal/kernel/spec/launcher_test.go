package spec

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A launcher whose options name no Runner runs nothing (R1): it refuses
// each command with ErrNotRun, saying the line that would have run, and one
// that names a Runner runs through it.
//
// What it costs when this fails: a launcher made without a Runner, a dry
// run's or a test's, runs tmux or superset for real, or refuses in words
// that do not say what it would have run.
func TestOptionsWithNoRunnerRefuseEveryCommandByItsLine(t *testing.T) {
	ctx := context.Background()
	_, err := LauncherOptions{}.Runner()(ctx, []string{"tmux", "new-session", "-s", "acme_hub", "it's"})
	var r *Refusal
	if !errors.Is(err, ErrNotRun) || !errors.As(err, &r) || !strings.HasSuffix(err.Error(), `this was not run: ["tmux" "new-session" "-s" "acme_hub" "it's"]`) {
		t.Errorf("no Runner: %v", err)
	}
	ran := 0
	run := func(context.Context, []string) ([]byte, error) { ran++; return []byte("ok"), nil }
	if out, err := (LauncherOptions{Run: run}).Runner()(ctx, []string{"tmux", "ls"}); err != nil || string(out) != "ok" || ran != 1 {
		t.Errorf("a Runner: %q %v, ran %d", out, err, ran)
	}
}

// A Retire's proof says, in R3's words, everything that is not settled: a
// reading not taken is unread, never clean.
//
// What it costs when this fails: a stop archives a workspace with work
// unsaved, or refuses one in words that do not say what is unsaved.
func TestSettledSaysWhatIsNotSettled(t *testing.T) {
	n := func(i int) *int { return &i }
	for _, c := range []struct {
		s    Settled
		want string
	}{
		{Settled{Agent: "builder-2", Dirty: n(0), Unpushed: n(0), StoodDown: true}, ""},
		{Settled{Agent: "builder-2", Dirty: n(3), Unpushed: n(1), StoodDown: true}, "not settled: builder-2 is dirty (3 files) and 1 commit unpushed: not retired"},
		{Settled{Agent: "e2e", Dirty: n(1), Unpushed: n(0)}, "not settled: e2e is dirty (1 file) and not stood down: not retired"},
		{Settled{Agent: "e2e", StoodDown: true}, "not settled: e2e is unread (its changes) and unread (what is unpushed): not retired"},
	} {
		err, got := c.s.Check(), ""
		if err != nil {
			got = err.Error()
		}
		if got != c.want || (err != nil && !errors.Is(err, ErrNotSettled)) {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}
}
