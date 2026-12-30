package lifecycle

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A watch round reads the phase: a state nobody watches is unattended with
// its tell, and an attended state, no [phase] or a phase that can't be read
// is attended, so a person is told as the routes say (R9).
//
// What it costs when this fails: the operator is pushed all night in a
// state nobody watches, or an unread phase silences every person's notice.
func TestAWatchRoundReadsWhetherNobodyWatches(t *testing.T) {
	t.Parallel()
	roster := "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n" +
		"[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n" +
		"[states.night]\nroles = [\"*\"]\nunattended = true\ntell = [\"approval\"]\n" +
		"[states.day]\nroles = [\"*\"]\n" +
		"\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"
	f, err := rostertree.ParseRoster("skein.toml", []byte(roster))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 9, 2, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		f          *domainroster.Formation
		src        *observe.FakePhase
		unattended bool
		tell       []string
	}{
		"unattended": {f, &observe.FakePhase{Body: []byte(`{"phase":"night","decision":"the operator"}`)}, true, []string{"approval"}},
		"attended":   {f, &observe.FakePhase{Body: []byte(`{"phase":"day","decision":"the operator"}`)}, false, nil},
		"unread":     {f, &observe.FakePhase{Err: errors.New("no origin")}, false, nil},
		"no phase":   {&domainroster.Formation{Project: "acme"}, &observe.FakePhase{}, false, nil},
	} {
		dirs := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}
		source := func(paths.Dirs, *domainroster.Formation) (observe.PhaseSource, error) { return c.src, nil }
		got, tell := Unattended(c.f, dirs, now, source)(t.Context())
		if got != c.unattended || (got && !slices.Equal(tell, c.tell)) {
			t.Errorf("%s: unattended %v, tell %q; want %v, %q", name, got, tell, c.unattended, c.tell)
		}
	}
}
