package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// With 86 agents down, their folders clean and still, a settled round after
// the tenth reads none of them and starts no git, and neither does a Command
// the Engine applies beside the rounds: it takes the readings they keep. Each
// folder read is about seven git programs (B-752).
//
// What it costs when this fails: every Command reads all 86 again, 567 git
// programs each, and every round 8, for as long as the Engine runs.
func TestSettledDownFoldersAreNotReadAgain(t *testing.T) { //nolint:paralleltest // it swaps the package's seams
	const down = 86
	p := newProject(t, heldFleet(down))
	now := time.Now()
	swap(t, &fleetNow, func() time.Time { return now })
	old := now.Add(-time.Hour)
	for _, a := range agentNames(down) {
		dot := filepath.Join(p.home, "agents", a, ".git")
		if err := os.MkdirAll(dot, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"HEAD": "ref: refs/heads/" + a + "\n", "index": "DIRC"} {
			if err := os.WriteFile(filepath.Join(dot, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, f := range []string{filepath.Join(dot, "HEAD"), filepath.Join(dot, "index"), dot, filepath.Dir(dot)} {
			if err := os.Chtimes(f, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	reads := 0
	swap(t, &gitRead, func(context.Context, string) (spec.Worktree, error) {
		reads++
		zero := 0
		return spec.Worktree{Dirty: &zero, Unpushed: &zero}, nil
	})
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	fl.AsRound()
	fl.roundLines()
	ctx := t.Context()
	bg := beside.New(ctx, fl.Dirs, fl.Roster.Project, fl.Now, func(string, ...any) {})
	defer bg.Wait()
	round := func() {
		var pl plan.Plan
		var release func()
		fl, pl, code, release = planRound(ctx, fl, func() func() { release, _ := loop.Turn(ctx, fl.Roster.Project); return release })
		if code != 0 {
			t.Fatalf("plan: %d", code)
		}
		plan.Apply(ctx, pl, fl.Agents, fl.World.Observed, hosted(Engine.Host, fl, fl.deps(ctx, nil)))
		endRound(ctx, release, fl, map[string]int{}, pl.OnDiskFloor(), bg)
		bg.Wait()
	}
	served := func() {
		c, code := openFleetIn(ctx, envDirs(t), p.file)
		if c == nil {
			t.Fatal(code)
		}
		c.read(context.WithValue(ctx, actingKey{}, &acting{agent: "builder-3", project: "acme"}))
	}
	want := func(what string, n int, do func()) (gits int64) {
		t.Helper()
		reads = 0
		was := runcost.Read(nil)
		do()
		if reads != n {
			t.Errorf("%s read %d down folders, want %d", what, reads, n)
		}
		for name, n := range runcost.Read(nil).Since(was).Starts {
			if strings.HasPrefix(name, "git ") {
				gits += n
			}
		}
		return gits
	}
	capture(t, func() int {
		want("a Command before any round", 8, served)
		for i := range 10 {
			want("a warm-up round", min(8, down-8*(i+1)), round)
			now = now.Add(30 * time.Second)
		}
		now = now.Add(time.Minute) // 6 minutes on, past what any reading is kept for alone
		if n := want("a settled round after the tenth", 0, round); n != 0 {
			t.Errorf("a settled round started %d git programs, want 0", n)
		}
		if n := want("a Command beside it", 0, served); n != 0 {
			t.Errorf("a Command started %d git programs, want 0", n)
		}
		now = now.Add(30 * time.Minute)
		want("a Command half an hour on", 8, served)
		return 0
	})
}

func agentNames(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "builder-" + strconv.Itoa(i)
	}
	return out
}
