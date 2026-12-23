package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// crashedBuilder is a fleet whose on-demand builder's pane is dead, started
// before the machine booted an hour ago, with [sweep] restart off. told says
// so in the ledger: until it runs, the builder's last start is from since the boot.
func crashedBuilder(t *testing.T) (p *project, told func()) {
	t.Helper()
	p = newProject(t, strings.Replace(asleepRoster, `reports_to   = "hub"`, "reports_to   = \"hub\"\nstart        = \"on-demand\"", 1)+"\n[sweep]\nrestart = false\n")
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.fake.Exit("acme", "builder", 137)
	p.fake.Hold("acme", "hub")
	p.session(t, map[string]string{"hub": "idle"})
	swap(t, &MachineInfo, func(string) machine.Info {
		b := time.Now().Add(-time.Hour)
		return machine.Info{Boot: &b, Disk: roomyDisk}
	})
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	line := func(at time.Time) {
		if err := ledger.Append(envDirs(t), ledger.Line{At: at, Project: "acme", Agent: "builder", Action: ledger.Started, Reason: "declared, not running"}); err != nil {
			t.Fatal(err)
		}
	}
	line(time.Now())
	return p, func() { line(time.Now().Add(-2 * time.Hour)) }
}

// workersRound is one round of the Engine's worker over p, inTurn run as it
// takes the fleet's turn, its plan made and not yet applied.
func workersRound(t *testing.T, p *project, inTurn func()) {
	t.Helper()
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	fl.AsRound()
	fl, pl, code, release := planRound(t.Context(), fl, func() func() { inTurn(); return func() {} })
	defer release()
	if code != 0 {
		t.Fatalf("the round: exit %d", code)
	}
	plan.Apply(t.Context(), pl, fl.Agents, fl.World.Observed, fl.deps(t.Context(), nil))
}

// A round of the Engine's worker that knows the host's reboot took an
// on-demand agent down starts it again, with [sweep] restart off too: where
// it knew as it planned, and where it learned it only in its turn.
//
// What it costs when this fails: the Engine's first round after a reboot
// closes every on-demand agent the crash killed and leaves it down.
func TestARoundRestartsAnOnDemandAgentTheHostRebootKilled(t *testing.T) { //nolint:paralleltest // serial: it swaps MachineInfo and con.DryRun()
	for _, when := range []string{"before the round", "in its turn"} { //nolint:paralleltest // serial: each swaps MachineInfo and con.DryRun()
		t.Run(when, func(t *testing.T) {
			p, told := crashedBuilder(t)
			inTurn := told
			if when == "before the round" {
				told()
				inTurn = func() {}
			}
			workersRound(t, p, inTurn)
			if said := strings.Join(lines(t), "\n"); len(p.starts()) != 1 || p.closes() != 1 || !strings.Contains(said, "a crash, not an exit") {
				t.Errorf("closes %d, starts %v, want the builder closed and started once as crashed:\n%s", p.closes(), p.starts(), said)
			}
		})
	}
}
