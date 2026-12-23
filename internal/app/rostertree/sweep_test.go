package rostertree

import (
	"strings"
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// [sweep] unset is a round each minute and the restart on, 30m after a
// start; each key set is read; and a value that is not a time, or an every
// outside 10s to 1h, is refused, naming the key.
func TestSweepDefaultsAndItsCheck(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(base+builder))
	if err != nil {
		t.Fatal(err)
	}
	if on, after := f.SweepRestart(); f.SweepEvery() != domainroster.DefaultSweepEvery || on != domainroster.DefaultSweepRestart || after != domainroster.DefaultRestartAfter ||
		domainroster.DefaultSweepEvery != time.Minute || !domainroster.DefaultSweepRestart || domainroster.DefaultRestartAfter != 30*time.Minute {
		t.Errorf("unset: %v, %v, %v", f.SweepEvery(), on, after)
	}
	f, err = ParseRoster("skein.toml", []byte(base+"[sweep]\nevery = \"5m\"\nrestart = false\nrestart_after = \"2h\"\n"+builder))
	if err != nil {
		t.Fatal(err)
	}
	if on, after := f.SweepRestart(); f.SweepEvery() != 5*time.Minute || on || after != 2*time.Hour {
		t.Errorf("set: %v, %v, %v", f.SweepEvery(), on, after)
	}
	for _, c := range []struct{ table, want string }{
		{"every = \"soon\"", `[sweep] every "soon" is not a time`},
		{"every = \"5s\"", `[sweep] every "5s" is outside 10s to 1h`},
		{"every = \"2h\"", `[sweep] every "2h" is outside 10s to 1h`},
		{"restart_after = \"later\"", `[sweep] restart_after "later" is not a time`},
		{"restart_window = \"0s\"", `[sweep] restart_window "0s" is not a time`},
		{"feed_for = \"soon\"", `[sweep] feed_for "soon" is not a time`},
		{"feed_for = \"0s\"", `[sweep] feed_for "0s" is not a time`},
		{"restart_gap = \"soon\"", `[sweep] restart_gap "soon" is not a time`},
		{"restart_max = -1", `[sweep] restart_max -1 is not a count`},
	} {
		if _, err := ParseRoster("skein.toml", []byte(base+"[sweep]\n"+c.table+"\n"+builder)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.table, err)
		}
	}
}

// The restart bound unset is 5 starts in 2h, the gap 1m; each key set is
// read.
func TestRestartBoundDefaultsAndSet(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(base+builder))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.FeedFor(); got != domainroster.DefaultFeedFor {
		t.Errorf("unset feed_for: %v", got)
	}
	if most, window, gap := f.RestartBound(); most != 5 || window != 2*time.Hour || gap != time.Minute {
		t.Errorf("unset: %d, %v, %v", most, window, gap)
	}
	f, err = ParseRoster("skein.toml", []byte(base+"[sweep]\nrestart_max = 3\nrestart_window = \"6h\"\nrestart_gap = \"5m\"\nfeed_for = \"20s\"\n"+builder))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.FeedFor(); got != 20*time.Second {
		t.Errorf("set feed_for: %v", got)
	}
	if most, window, gap := f.RestartBound(); most != 3 || window != 6*time.Hour || gap != 5*time.Minute {
		t.Errorf("set: %d, %v, %v", most, window, gap)
	}
}
