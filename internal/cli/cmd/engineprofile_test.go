package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engine profile says where the files are once they are whole, says why where
// they are not, refuses with the Engine's reason where another is written, and
// asks the Engine nothing for a dry run. An agent gets it as a person does.
//
// What it costs when this fails: a person reads half a profile as a whole one,
// or a dry run has the Engine write files.
func TestEngineProfile(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineProfiler and sets SKEIN_AGENT
	d := paths.Dirs{State: isolate.TempDir(t)}
	dir := filepath.Join(d.State, "profile")
	busy := errors.New("one at a time")
	for name, c := range map[string]struct {
		who       string
		dry       bool
		ask, wait error
		asked     bool
		code      int
		say       string
	}{
		"whole":     {asked: true, say: filepath.Join(dir, "after")},
		"an agent":  {who: "builder-2", asked: true, say: filepath.Join(dir, "after")},
		"another's": {wait: fmt.Errorf("%w: until 12:00:30", busy), asked: true, code: ending.Code(ending.Refused), say: "until 12:00:30"},
		"dry":       {dry: true, say: "would have the Engine write"},
		"not asked": {ask: errors.New("no room"), asked: true, code: ending.Code(ending.Failed), say: "no room"},
		"not whole": {wait: errors.New("did not take the ask"), asked: true, code: ending.Code(ending.Failed), say: "did not take the ask"},
	} {
		asked := false
		swap(t, &EngineProfiler, EngineProfiles{
			Ask:  func(string, time.Duration, time.Time) (string, error) { asked = true; return dir, c.ask },
			Wait: func(context.Context, string, string, time.Duration) error { return c.wait },
			Busy: busy, CPU: "cpu", Before: "before", After: "after",
		})
		t.Setenv("SKEIN_AGENT", c.who)
		con.SetDryRun(c.dry)
		said, code := capture(t, func() int { return EngineProfile(t.Context(), d) })
		con.SetDryRun(false)
		if code != c.code || asked != c.asked || !strings.Contains(said, c.say) {
			t.Errorf("%s: exit %d, asked %t, want %d, %t and %q:\n%s", name, code, asked, c.code, c.asked, c.say, said)
		}
	}
}
