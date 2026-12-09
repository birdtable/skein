package cswap_test

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/adapters/account/cswap"
)

// Doctor lists every window a reading holds, named as the plan names it
// when it holds a start, a window not read as not read.
//
// What it costs when this fails: an account whose model-scoped week is
// spent reads in doctor as one with room, and a person cannot see why the
// plan holds a start.
func TestDoctorListsEveryWindowAReadingHolds(t *testing.T) {
	t.Parallel()
	pct := func(v float64) *float64 { return &v }
	for name, c := range map[string]struct {
		a    cswap.Account
		want []string
	}{
		"both and a scoped week": {cswap.Account{SessionPct: pct(40), WeekPct: pct(10), Scoped: []cswap.Scoped{{Name: "plan-a", Pct: pct(97)}}},
			[]string{"5-hour 40%", "7-day 10%", "plan-a 7-day 97%"}},
		"weekly only": {cswap.Account{NoSession: true, WeekPct: pct(10)}, []string{"7-day 10%"}},
		"not read":    {cswap.Account{Scoped: []cswap.Scoped{{Name: "plan-a"}}}, []string{"5-hour not read", "7-day not read", "plan-a 7-day not read"}},
		"scoped unread": {cswap.Account{NoSession: true, WeekPct: pct(10), ScopedWhy: "not a list of windows"},
			[]string{"7-day 10%", "scoped weeks not read: not a list of windows"}},
	} {
		if got := c.a.Windows(); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
