package cmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// engine enable and disable touch the unit in no way: as asked already is
// done, a change fails saying it is not built, a dry run too, and an agent is refused.
//
// What it costs when this fails: a person who turns start at login on or
// off finds the Engine started or stopped under their agents.
func TestEngineEnableAndDisableNeverStartOrStopTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps launchd and con.DryRun()
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name, who string
		on, dry   bool
		installed bool
		code      int
		say       string
	}{
		{name: "enable, dry", on: true, dry: true, code: ending.Code(ending.Failed), say: "can't yet turn start at login"},
		{name: "enable", on: true, code: ending.Code(ending.Failed), say: "can't yet turn start at login"},
		{name: "enable, on already", on: true, installed: true, say: "already on"},
		{name: "disable, off already", say: "already off"},
		{name: "an agent", who: "hub", on: true, code: ending.Code(ending.Refused), say: "hub is an agent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: c.installed}}
			engineHere(t, &fakeDoor{}, unit)
			swap(t, &launchdHere, true)
			dryRun(t, c.dry)
			out, code := capture(t, func() int { return engineAtLogin(t.Context(), c.who, c.on) })
			if code != c.code || unit.starts != 0 || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, %d starts; want %d, none, saying %q:\n%s", code, unit.starts, c.code, c.say, out)
			}
		})
	}
}

// engine logs -f prints only what follows what it has shown.
//
// What it costs when this fails: a followed log repeats itself, or drops
// lines.
func TestEngineLogsFollowPrintsOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ shown, now, want []string }{
		{shown: []string{"a", "b"}, now: []string{"a", "b", "c"}, want: []string{"c"}},
		{shown: []string{"a", "b"}, now: []string{"b", "c"}, want: []string{"c"}},
		{shown: []string{"a"}, now: []string{"a"}, want: []string{}},
		{shown: []string{"a"}, now: []string{"x", "y"}, want: []string{"x", "y"}},
	} {
		if got := after(c.shown, c.now); !slices.Equal(got, c.want) {
			t.Errorf("after %v, %v is %q, want %q", c.shown, c.now, got, c.want)
		}
	}
}
