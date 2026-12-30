package cmd

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
)

// fleet remove is refused while an agent of the fleet runs, naming it, in a
// dry run too, which is what the question is asked over. With none running the
// fleet is dropped, and so is one whose skein.toml is gone, whatever runs.
//
// What it costs when this fails: a fleet leaves the list while its agents
// work, and nothing looks after them; or one whose folder is gone can never
// be dropped.
func TestAFleetIsNotDroppedWhileItsAgentRuns(t *testing.T) { //nolint:paralleltest // serial: the folders are the environment's, and it sets con.DryRun()
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name            string
		runs, dry, gone bool
		code            int
		cause           reasons.Token
		says            string
		listed          bool
	}{
		{name: "one runs", runs: true, code: ending.Code(ending.Refused), cause: reasons.CauseAgentsRunning, says: "acme/builder", listed: true},
		{name: "one runs, dry", runs: true, dry: true, code: ending.Code(ending.Refused), cause: reasons.CauseAgentsRunning, says: "acme was not dropped: 1 agent runs", listed: true},
		{name: "none runs, dry", dry: true, says: "would forget", listed: true},
		{name: "none runs", says: "forgot acme"},
		{name: "its file is gone", runs: true, gone: true, says: "forgot acme"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, parkRoster)
			d := envDirs(t)
			if _, err := registry.Register(d, "acme", p.file, time.Unix(1, 0)); err != nil {
				t.Fatal(err)
			}
			if c.runs {
				p.worktree(t, "builder")
				p.fake.Hold("acme", "builder")
				p.session(t, map[string]string{"builder": "idle"})
			}
			if c.gone {
				if err := os.Remove(p.file); err != nil {
					t.Fatal(err)
				}
			}
			dryRun(t, c.dry)
			cause, code, out := causeOf(t, func() int { return ProjectsForget(t.Context(), d, "acme") })
			if code != c.code || cause != c.cause || !strings.Contains(out, c.says) {
				t.Errorf("exit %d for %q, want %d for %q, saying %q:\n%s", code, cause, c.code, c.cause, c.says, out)
			}
			entries, err := registry.Read(d)
			if _, listed := registry.Find(entries, "acme"); err != nil || listed != c.listed {
				t.Errorf("acme on the list is %v, %v, want %v", listed, err, c.listed)
			}
		})
	}
}
