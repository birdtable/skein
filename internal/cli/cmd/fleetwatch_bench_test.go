package cmd

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/plan"
)

// heldFleet is a roster of n on-demand agents in one repo, none of which a
// round starts: a fleet with every agent held, as the Engine's worker keeps
// it between starts.
func heldFleet(n int) string {
	var b strings.Builder
	b.WriteString("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 30\n\n[agents]\n")
	for i := range n {
		fmt.Fprintf(&b, "builder-%d = { kind = \"builder\", repo = \"me/acme\", start = \"on-demand\" }\n", i)
	}
	return b.String()
}

// BenchmarkAHeldFleetsRound is one round of the Engine's worker, as
// watchFleet's Round runs it, over 22 held agents, 10 with a folder: the
// roster read again, the world read, the plan made and applied, the round
// ended. Run with -cpuprofile to see where a round's time goes.
func BenchmarkAHeldFleetsRound(b *testing.B) {
	p := newProject(b, heldFleet(22))
	for i := range 10 {
		p.worktree(b, fmt.Sprintf("builder-%d", i))
	}
	dryRun(b, false)
	if err := ensurePlugin(envDirs(b)); err != nil {
		b.Fatal(err)
	}
	fl, code := openFleet(envDirs(b), p.file)
	if fl == nil {
		b.Fatal(code)
	}
	fl.AsRound()
	book := plan.LedgerOf(fl.Dirs, fl.Roster.Project)
	ctx := context.Background()
	nudged := map[string]int{}
	bg := beside.New(b.Context(), fl.Dirs, fl.Roster.Project, fl.Now, func(string, ...any) {})
	defer bg.Wait()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		roundRepairs(ctx, fl)
		fl = reread(ctx, fl)
		fl.Mark = plan.MarkNow(book)
		pl, code := planFor(ctx, fl)
		if code != 0 {
			b.Fatalf("plan: %d", code)
		}
		release, _ := loop.Turn(ctx, fl.Roster.Project)
		plan.Apply(ctx, pl, fl.Agents, fl.World.Observed, hosted(Engine.Host, fl, fl.deps(b.Context(), nil)))
		endRound(ctx, release, fl, nudged, pl.OnDiskFloor(), bg)
	}
}
