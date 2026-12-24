package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// onTheSocket writes what a round gives as the Engine's client puts it on its
// socket, and keeps nothing.
type onTheSocket struct{ spec.GivenCopies }

func (onTheSocket) PutGiven(_ context.Context, project, _ string, g spec.Given) error {
	_, err := json.Marshal(spec.EngineGivenOf(project, g)) //nolint:forbidigo // cli.output.2: what the client puts on the socket, printed nowhere
	return err
}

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

// longDenies is a kind's deny line of n rules: programs' commands, some open
// on a *, and some of skein's old names.
func longDenies(n int) string {
	rules := make([]string, 0, n)
	for i := range n {
		switch i % 4 {
		case 0:
			rules = append(rules, fmt.Sprintf("Bash(tool-%d push *)", i))
		case 1:
			rules = append(rules, fmt.Sprintf("Bash(*; tool-%d delete *)", i))
		case 2:
			rules = append(rules, fmt.Sprintf("Bash(tool-%d * --force*)", i))
		default:
			rules = append(rules, fmt.Sprintf("Bash(skein stop agent-%d*)", i))
		}
	}
	return "deny = [\"" + strings.Join(rules, "\", \"") + "\"]\n"
}

// BenchmarkAHeldFleetsRound is one round of the Engine's worker, as
// watchFleet's Round runs it, over 22 held agents, 10 with a folder: the
// roster read again, the world read, the plan made and applied, the round
// ended. Run with -cpuprofile to see where a round's time goes.
func BenchmarkAHeldFleetsRound(b *testing.B) { benchRound(b, 22, 0) }

// BenchmarkARoundUnder1200Denies is the same round over 26 agents whose kind
// denies 1,200 rules, a third of them skein's old names or open on a *.
func BenchmarkARoundUnder1200Denies(b *testing.B) { benchRound(b, 26, 1200) }

// benchRound is the round over n held agents, whose kind denies denies rules.
func benchRound(b *testing.B, n, denies int) {
	b.Helper()
	p := newProject(b, heldFleet(n))
	if denies > 0 {
		kind := filepath.Join(filepath.Dir(p.file), "kinds", "builder.toml")
		if err := os.MkdirAll(filepath.Dir(kind), 0o700); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(kind, []byte(longDenies(denies)), 0o600); err != nil {
			b.Fatal(err)
		}
	}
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
	swap(b, &EngineGiven, func(string) spec.GivenCopies { return onTheSocket{} })
	give := givenAfter(ctx, lifecycle.NewRecorder(spec.Wired))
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
		give(fl)
	}
}
