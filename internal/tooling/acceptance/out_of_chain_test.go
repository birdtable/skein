package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// outOfChainSend runs skein agent send --apply from sender to agent in the
// two-team roster of testdata/out-of-chain, and is the run and the ledger's
// count of out-of-chain lines.
func outOfChainSend(t *testing.T, sender, agent string) (clitest.Result, int) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	b, err := os.ReadFile(filepath.Join("testdata", "out-of-chain", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skein.toml"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", agent))
	env["SKEIN_AGENT"] = sender
	r := run("agent", "send", agent, "see https://github.com/me/tidy/issues/1", "--apply")
	led := enginetest.Ledger(t, env, "tidy")
	n := strings.Count(led, `"out-of-chain"`)
	return r, n
}

// Through the binary: a note between agents that no chain of
// command and no lane joins is delivered, the sender sees a warning naming
// the chain, and one count is written; a note inside the chain or a lane
// has neither.
//
// What it costs when this fails: a lead's note to another team goes out
// unmarked and uncounted, or is refused and the work it carried stalls.
func TestOutOfChain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, from, to string
		warned         bool
	}{
		{"another team", "builder-2", "reviewer", true},
		{"its lead", "builder-2", "hub", false},
		{"a sibling", "builder-2", "builder-3", false},
		{"a lane", "builder-2", "checker", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, n := outOfChainSend(t, c.from, c.to)
			if r.Code != 0 || !strings.Contains(r.Out(), "posted to "+c.to) {
				t.Fatalf("not delivered: exit %d:\n%s", r.Code, r.Out())
			}
			warned := strings.Contains(r.Stderr, "share no chain of command or lane")
			if warned != c.warned || (c.warned && n != 1) || (!c.warned && n != 0) {
				t.Errorf("warned %v, count %d, want warned %v:\n%s", warned, n, c.warned, r.Out())
			}
		})
	}
}
