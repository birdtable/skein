package observe

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A limited agent's note takes its account's reset in place of "reset
// unread" and gives it, keeps what status added after it, and stays unread
// where no full window is read; any other note is left as it is.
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
		{contract.LimitNote + "; 1 note held", true, []spec.UsageWindow{{Pct: &empty, Reset: &reset}}, contract.LimitNote + "; 1 note held"},
		{"parked", true, week, "parked"},
	} {
		got, until := LimitedNote(c.note, c.read, c.windows, now)
		if got != c.want || until.IsZero() == strings.Contains(got, "until") {
			t.Errorf("%q: %q with the reset %v, want %q", c.note, got, until, c.want)
		}
	}
}
