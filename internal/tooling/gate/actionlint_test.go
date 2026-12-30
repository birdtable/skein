package main

import (
	"os"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The actionlint member starts its tool on each system: a workflow with a fault
// ends it 1, naming the fault, where a tool the shell can't find ends 127.
//
// What it costs when this fails: no push from that system gets past the hook.
func TestTheActionlintMemberStartsItsTool(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{
		members: member("actionlint", "pre-push", 5, ""),
		budgets: limit("actionlint", 600),
		files: map[string]string{
			".github/workflows/plant.yml": "on: puhs\njobs:\n  plant:\n    runs-on: ubuntu-latest\n    steps:\n      - run: 'true'\n",
		},
	})
	if out, code := isolate.Exec(t, p.dir, testkit.Clean(os.Environ()), "", "git", "init", "-q"); code != 0 {
		t.Fatalf("git init: exit %d\n%s", code, out)
	}
	out, _ := p.run(t, nil, "actionlint", "LOAD=1000")
	if rc, log := p.result("actionlint.rc"), p.result("actionlint.log"); rc != "1\n" || !strings.Contains(log, "puhs") {
		t.Errorf("actionlint ended %q, not 1 naming the planted fault:\n%s", rc, out)
	}
}
