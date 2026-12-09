package observe

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A limited agent's note takes its account's reset in place of "reset
// unread", keeps what status added after it, and goes once the limit has
// passed; any other note is left as it is.
//
// What it costs when this fails: status says a limited agent's reset is
// unread while the switcher read it, or a held note's words are lost.
func TestALimitedNoteSaysItsReset(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	full, empty, reset := 100.0, 2.0, now.Add(150*time.Minute)
	week := []spec.UsageWindow{{Pct: &full, Reset: &reset}}
	for _, c := range []struct {
		note    string
		read    bool
		windows []spec.UsageWindow
		want    string
	}{
		{contract.LimitNote, true, week, "limit, until 14:30Z"},
		{contract.LimitNote + "; 1 note held", true, week, "limit, until 14:30Z; 1 note held"},
		{contract.LimitNote, false, nil, contract.LimitNote},
		{contract.LimitNote + "; 1 note held", true, []spec.UsageWindow{{Pct: &empty, Reset: &reset}}, "1 note held"},
		{"parked", true, week, "parked"},
	} {
		if got := LimitedNote(c.note, c.read, c.windows, now); got != c.want {
			t.Errorf("%q: %q, want %q", c.note, got, c.want)
		}
	}
}
