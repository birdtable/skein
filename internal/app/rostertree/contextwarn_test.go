package rostertree

import (
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// context_warn is a share of the context limit from 50 to 95 percent and
// context_window a time from 5 minutes to 2 hours: check refuses either
// outside its range, saying the range, and unset each is its default.
//
// What it costs when this fails: a roster warns at 5% every round, or at
// 100% after compaction has already run, and nothing says why.
func TestTheContextWarningsShareAndWindowAreCheckedAndDefaulted(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		key  string
		val  any
		good bool
	}{
		{"context_warn", int64(80), true}, {"context_warn", int64(50), true}, {"context_warn", int64(95), true},
		{"context_warn", int64(40), false}, {"context_warn", int64(100), false},
		{"context_window", "30m", true}, {"context_window", "2h", true},
		{"context_window", "1m", false}, {"context_window", "3h", false}, {"context_window", "soon", false},
	} {
		if why := domainroster.CheckSetting(c.key, c.val); (why == "") != c.good {
			t.Errorf("%s = %v: %q", c.key, c.val, why)
		}
	}
	var e domainroster.Effective
	if e.WarnShare() != domainroster.DefaultContextWarn || e.RiseWindow() != domainroster.DefaultContextWindow {
		t.Errorf("unset: %d and %s", e.WarnShare(), e.RiseWindow())
	}
	e.ContextWarn, e.ContextWindow = 90, "10m"
	if e.WarnShare() != 90 || e.RiseWindow() != 10*time.Minute {
		t.Errorf("set: %d and %s", e.WarnShare(), e.RiseWindow())
	}
}
