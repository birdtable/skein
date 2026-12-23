package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

// A start whose agent a round of the Engine's started, or whose room another
// took, between the caller's plan and the worker's apply ends in the caller's
// terminal on what came of the agent: that it runs, or that it is queued and
// why. The control: a start the worker made says started 1.
//
// What it costs when this fails: a person reads "the Engine applied it" and is
// not told whether their agent runs or waits.
func TestAStartTheWorkerFindsDoneOrFullSaysWhatCameOfIt(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	const hub = "\n[[agent]]\nname     = \"hub\"\nrole     = \"builder\"\nrepo     = \"me/acme\"\nworktree = \"hub\"\n"
	roster := strings.Replace(parkRoster, "cap = 2", "cap = 1", 1) + hub
	for name, c := range map[string]struct {
		meanwhile string // the agent that came to run after the caller's plan
		want      []string
		starts    int
	}{
		"started":         {"", []string{"started 1"}, 1},
		"already running": {"builder", []string{"done       builder is already running, idle"}, 0},
		"queued":          {"hub", []string{"stopped at 0 started, 1 queued", "cap 1 reached", string(reasons.CauseQueued)}, 0},
	} {
		var p *project
		p, _ = enginedOver(t, roster, func() {
			if c.meanwhile != "" {
				p.fake.Hold("acme", c.meanwhile)
				p.session(t, map[string]string{c.meanwhile: "idle"})
			}
		})
		p.worktree(t, "hub")
		out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
		_, said, _ := strings.Cut(out, "the Engine applied it")
		if code != 0 || len(p.starts()) != c.starts {
			t.Errorf("%s: exit %d, starts %v, want 0 and %d\n%s", name, code, p.starts(), c.starts, out)
		}
		for _, want := range c.want {
			if !strings.Contains(said, want) {
				t.Errorf("%s: the caller's closing words lack %q:\n%s", name, want, out)
			}
		}
	}
}
