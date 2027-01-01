//go:build cgo

package acceptance

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	clauderuntime "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/perf"
)

// budgetRuns is how many times the run serves each command, the cost the
// mean of them.
const budgetRuns = 3

// budgetFewAgents is the roster the growth is measured from, against the
// fleet's 40.
const budgetFewAgents = 10

// The Engine's budget run: a real skein-engine and the worker inside it,
// on the made-up fleet's database written through the store's own writer
// (perf.WriteFleetDB), at two sizes of the same 40 agents. At each it
// warms up, serves each command budgetRuns times (a status, a send, an
// up that changes nothing and a start of a job on a machine with a week of
// job runs, each the mean of the runs no round of the
// worker overlapped, and a park the worker serves and refuses), none of
// them running into the database's memory bound, reading the Engine's own
// cost around each, and the worker's for the park, and
// then reads the worker's rounds as the worker measured them, from the
// same skein engine --json a person reads. Around each command line it
// logs the door's routes each asker called and their time: a reader whose
// time grows with the history is one a command still reads whole. It
// prints the table of a round and each command at both sizes, and at the
// epic's sizes fails on a limit of internal/tooling/perf/budget.json
// broken: a count at the large size, or its ratio over the small. The
// limits are the epic's sizes' figures, so a run at the small sizes prints
// the table and holds none, but for what a command line's own process
// runs, its launcher calls and git reads, which no history grows: those
// are held at every size (budget.json's each). The roster's agents work in
// several repos, each clone made but one, so a plan that reads every
// clone where it starts in none fails at any size.
//
// It runs only with SKEIN_BENCH=1. SKEIN_BUDGET_SCALE=1 takes the epic's
// sizes, three weeks past 200 MB against three days, built only on a
// hosted runner; without it, a small fleet's week against its day.
// SKEIN_BUDGET_FIXTURES names the folder the databases are kept in by
// their key (perf.FleetDB.Key), a run's cache; without it, a folder of the
// case's own.
//
// What it costs when this fails: a round or a command that does more as
// the fleet's history grows passes the drain, and the Engine's CPU grows
// with every day a fleet keeps.
func TestTheBudgetRunHoldsARoundAndEachCommand(t *testing.T) {
	t.Parallel()
	if os.Getenv("SKEIN_BENCH") != "1" {
		t.Log("budget run   not run: it runs a real Engine on the made-up fleet only with SKEIN_BENCH=1")
		return
	}
	cache := os.Getenv("SKEIN_BUDGET_FIXTURES")
	if cache == "" {
		cache = isolate.TempDir(t)
	}
	scale := os.Getenv("SKEIN_BUDGET_SCALE") == "1"
	small, large := perf.BudgetSizes(scale, 1)
	limits, err := perf.ReadLimits()
	if err != nil {
		t.Fatal(err)
	}
	rs, rl := budgetRun(t, cache, small), budgetRun(t, cache, large)
	t.Log("\n" + perf.Table(rs, rl, limits))
	// the roster's growth: the small history's agents again, 10 of them against its 40
	few := budgetRun(t, cache, perf.FewAgents(small, budgetFewAgents))
	t.Log("\n" + perf.AgentsTable(few, rs, limits))
	for _, unheld := range perf.Unheld(rs, limits) {
		t.Error(unheld)
	}
	for _, broken := range perf.CheckEach([]perf.Run{rs, rl, few}, limits) { // what a command line runs, held at any size
		t.Error(broken)
	}
	if !scale {
		t.Log("budget run   limits not held: budget.json holds the epic's sizes, and SKEIN_BUDGET_SCALE=1 runs them")
		return
	}
	for _, broken := range append(perf.Check(rs, rl, limits), perf.CheckAgents(few, rs, limits)...) {
		t.Error(broken)
	}
}

// budgetFleet is a size's fleet up: the fleet's database from cache, a
// machine whose roster names its agents, and the Engine owning it.
func budgetFleet(t *testing.T, cache string, s perf.FleetDB) (context.Context, engineclient.Client, map[string]string, string) {
	t.Helper()
	// building the fleet's database and its ledger is a cache step, not the run: it has its own
	// time, since the epic's sizes take longer than the run's ten minutes on a hosted runner
	build, cancelBuild := context.WithTimeout(t.Context(), 45*time.Minute)
	defer cancelBuild()
	bulk := s
	bulk.Ledger = 0 // the ledger is appended after, naming this machine, whose chain a round reads
	db, wrote, err := perf.CachedFleetDB(build, cache, bulk)
	if err != nil {
		t.Fatal(err)
	}
	if wrote != nil {
		t.Logf("built %s: %d events, %d with content, %.1f MB in %s", bulk.Key(), wrote.Events, wrote.Payloads,
			float64(wrote.Bytes)/(1<<20), wrote.Took.Round(time.Second))
	}
	dir, env, run := unkeptFleetMachine(t)
	env[clitest.VarState] = testkit.ShortDir(t) // the Engine's socket is in the state folder, held to a socket path's length
	// before the first command, whose skein-database then holds the machine's database
	began := time.Now()
	if err := perf.AppendJobRuns(build, paths.Dirs{State: filepath.Join(env[clitest.VarState], "skein")}, s, event.LocalMachine(), began); err != nil {
		t.Fatal(err)
	}
	t.Logf("the machine's %d job runs appended in %s", s.JobRuns, time.Since(began).Round(time.Second))
	roster := budgetRoster(t, dir, env, run, s.Agents)
	fleetDB := filepath.Join(env[clitest.VarState], "skein", perf.Project, "fleet.duckdb")
	if err := copyFile(db, fleetDB); err != nil {
		t.Fatal(err)
	}
	began = time.Now()
	if n, err := perf.AppendFleetLedger(build, fleetDB, s, event.LocalMachine()); err != nil || n != s.Agents*s.Days*s.Ledger {
		t.Fatalf("the fleet's ledger: %d lines, %v", n, err)
	}
	t.Logf("%d agents, %d days: the ledger's %d lines appended in %s", s.Agents, s.Days, s.Agents*s.Days*s.Ledger, time.Since(began).Round(time.Second))
	if n, err := perf.AppendRecentEvents(build, fleetDB, s, time.Now()); err != nil || n != s.Agents*s.Recent {
		t.Fatalf("the fleet's day in the window: %d events, %v", n, err)
	}
	budgetJob(t, env)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	t.Cleanup(cancel)
	engine, client := engineUp(ctx, t, installedEngine(t, nil), dir, env)
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := client.Own(ctx, spec.Fleet{Name: perf.Project, File: roster}); err != nil {
		t.Fatalf("own %s: %v\n%s", perf.Project, err, engine.Out())
	}
	return ctx, client, env, roster
}

// budgetRun is one size's run: the fleet up, and the costs read.
func budgetRun(t *testing.T, cache string, s perf.FleetDB) perf.Run {
	t.Helper()
	ctx, client, env, roster := budgetFleet(t, cache, s)
	warm := workerRounds(ctx, t, client, time.Time{}) // the cold start's round, which a steady round is not
	mark := warm[len(warm)-1].At

	traced := func(args ...string) clitest.Result { // each command line says its launcher calls and git reads
		t.Helper()
		e := maps.Clone(env)
		e[runcost.TraceEnv] = "1"
		return clitest.RunIn(t, filepath.Dir(roster), e, args...) // the folder init wrote the roster in, where run runs
	}
	// what was kept of the clones is dropped, so the first command reads each
	// with git, and those measured find what it kept. A round that read no
	// clone kept nothing, so a command that does goes before the look.
	if r := clitest.RunIn(t, filepath.Dir(roster), env, "fleet", "show"); r.Code > 1 {
		t.Fatalf("status: exit %d:\n%s", r.Code, r.Out())
	}
	kept := filepath.Join(env[clitest.VarCache], "skein", "_machine", "git")
	dropKept(ctx, t, kept)
	if r := traced("fleet", "show"); r.Code > 1 {
		t.Fatalf("status: exit %d:\n%s", r.Code, r.Out())
	} else if n := perf.TraceCounts(r.Stderr)[perf.GitReads]; n == 0 {
		t.Fatal("a status with nothing kept read no clone with git, so the reads of those after it say nothing")
	}
	out := perf.Run{Agents: s.Agents, Days: s.Days}
	for _, c := range []struct {
		what string
		args []string
	}{
		{perf.CostStatus, []string{"fleet", "show"}},
		{perf.CostSend, []string{"agent", "send", "agent-001", "the tests are green", "--dry-run"}},
		{perf.CostUp, []string{"fleet", "start", "--dry-run"}},
		{perf.CostJob, []string{"job", "budget", "--", "true"}},
	} {
		out.Costs = append(out.Costs, served(ctx, t, client, traced, c.what, c.args))
	}
	out.Costs = append(out.Costs, servedPark(ctx, t, client, env, roster))
	rounds := alone(ctx, t, client, mark)
	for _, r := range rounds {
		t.Logf("round  ended %s  %6.0f ms  asks %d  lines %d  alloc %d  processes %d %v  why %q", r.At.Format("15:04:05.000"), r.WallMS, r.LedgerAsks, r.LedgerLines, r.AllocBytes, r.Children, r.Starts, r.Why)
	}
	c := perf.Cost{What: perf.CostRound, Runs: len(rounds), Counts: map[string]float64{}}
	for _, r := range rounds {
		c.Counts[perf.LedgerAsks] += float64(r.LedgerAsks) / float64(len(rounds))
		c.Counts[perf.LedgerLines] += float64(r.LedgerLines) / float64(len(rounds))
		c.Counts[perf.AllocBytes] += float64(r.AllocBytes) / float64(len(rounds))
		c.Counts[perf.Processes] += float64(r.Children) / float64(len(rounds))
	}
	out.Costs = append([]perf.Cost{c}, out.Costs...)
	return out
}

// dropKept removes dir once facts of a clone are kept in it: a round leaves
// folders to be read beside it, so they may come after the round's end, and
// one still being written holds the removal up.
func dropKept(ctx context.Context, t *testing.T, dir string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		files, err := os.ReadDir(dir)
		if len(files) > 0 {
			if err = os.RemoveAll(dir); err == nil {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("a minute after a round, no clone's facts are kept in %s, or they can't be removed: %d files, %v", dir, len(files), err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// budgetJob gives the machine at env the job whose start the run measures.
func budgetJob(t *testing.T, env map[string]string) {
	t.Helper()
	file := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	was, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, enginetest.Machine(string(was)+"\n[jobs.budget]\nslots = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// budgetRepos is how many repos the roster's agents work in: the
// project's own, init's, and the rest each with its main clone made, as a
// fleet's clones stand once its agents ran. A command's plan that reads
// every repo's clone, where it starts in none, shows in its git reads.
const budgetRepos = 5

// budgetRoster is the roster init writes for the made-up fleet, grown to
// name its agents, each started on demand, in budgetRepos repos, and
// builder's worktree pushed. agent-001, whom the run's send names, works in
// init's repo, whose clone is not made, so the send's wake starts nothing.
func budgetRoster(t *testing.T, dir string, env map[string]string, run func(...string) clitest.Result, agents int) string {
	t.Helper()
	repo := "me/" + perf.Project
	if r := run("fleet", "init", "--name", perf.Project, "--repo", repo); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	home := filepath.Join(env[clitest.VarData], "skein", perf.Project)
	for k := range budgetRepos {
		if k != 1 {
			clitest.Pushed(t, filepath.Join(home, "repos", "me", fmt.Sprintf("%s-%d", perf.Project, k)))
		}
	}
	var more strings.Builder
	for i := range agents {
		in := repo
		if k := i % budgetRepos; k != 1 {
			in = fmt.Sprintf("me/%s-%d", perf.Project, k)
		}
		fmt.Fprintf(&more, "agent-%03d = { kind = \"builder\", repo = %q, start = \"on-demand\" }\n", i, in)
	}
	line := fmt.Sprintf("repo = %q }\n", repo)
	grown := strings.Replace(string(b), line, fmt.Sprintf("repo = %q, start = \"on-demand\" }\n", repo)+more.String(), 1)
	if err := os.WriteFile(roster, []byte(grown), 0o600); err != nil || grown == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	pushed(t, filepath.Join(home, "agents", "builder-1"))
	return roster
}

// served is what the Engine spent serving args, named what, the mean of budgetRuns
// runs: its own allocations and calls into C around each, less what the
// reading of them costs; and what the command line's own process ran, its
// launcher calls and git reads as its trace says them (perf.TraceCounts),
// the mean of every run, since no round of the worker is in them. The Engine's cost is every asker's, so a run a
// round of the worker overlapped counts that round's door reads too: the
// mean is of the runs no round the worker has told of overlapped, or of
// every run where each was, said. It makes budgetRuns runs and waits for
// no round after them: each send writes ledger lines a round then reads,
// and a longer phase takes in the safety rounds that catch up on them, so
// either would raise the rounds' lines measured beside the commands.
func served(ctx context.Context, t *testing.T, client engineclient.Client, run func(...string) clitest.Result, what string, args []string) perf.Cost {
	t.Helper()
	reading := costDelta(t, engineCost(ctx, t, client), engineCost(ctx, t, client))
	type ran struct {
		when interval
		cost spent
	}
	var runs []ran
	ranCounts := map[string]float64{}
	was := engineRoutes(ctx, t, client)
	for range budgetRuns {
		before, from := engineCost(ctx, t, client), time.Now()
		r := run(args...)
		if r.Code > 1 { // 1 is a refusal said, as a send's wake of an agent with no remote here: served all the same
			t.Fatalf("%s: exit %d:\n%s", strings.Join(args, " "), r.Code, r.Out())
		}
		// a database at its bound is no refusal of the command's: the fleet's
		// three weeks fit its default share, or a send wakes no agent
		if strings.Contains(r.Out(), spec.ErrDatabaseAtBound.Error()) {
			t.Fatalf("%s: a read ran into the database's bound:\n%s", strings.Join(args, " "), r.Out())
		}
		d := costDelta(t, before, engineCost(ctx, t, client))
		for n, v := range perf.TraceCounts(r.Stderr) {
			ranCounts[n] += v / budgetRuns
		}
		if len(runs) == 0 {
			logRan(t, what, r.Stderr)
		}
		runs = append(runs, ran{interval{from, time.Now()}, spent{max(d.AllocBytes-reading.AllocBytes, 0), max(d.CgoCalls-reading.CgoCalls, 0)}})
	}
	logRoutes(t, what, was, engineRoutes(ctx, t, client), len(runs))
	rounds := workerRounds(ctx, t, client, runs[0].when.from.Add(-time.Minute)) // every round that could overlap a run
	var clean []ran
	for _, r := range runs {
		if !slices.ContainsFunc(rounds, func(x spec.EngineRound) bool { return span(x).overlaps(r.when) }) {
			clean = append(clean, r)
		}
	}
	if len(clean) == 0 {
		t.Logf("%-6s every run of %d overlapped a round of the worker: the mean is of them all", what, len(runs))
		clean = runs
	}
	c := perf.Cost{What: what, Runs: len(clean), Counts: ranCounts}
	for _, r := range clean {
		c.Counts[perf.AllocBytes] += r.cost.AllocBytes / float64(len(clean))
		c.Counts[perf.CgoCalls] += r.cost.CgoCalls / float64(len(clean))
	}
	return c
}

// logRan logs the programs what's first run ran, from its trace: the
// launcher's calls and git's reads its counts are of.
func logRan(t *testing.T, what, stderr string) {
	t.Helper()
	for line := range strings.Lines(stderr) {
		if p, ok := strings.CutPrefix(line, "trace "); ok && !strings.HasPrefix(p, "engine ") {
			t.Logf("%-6s ran %s", what, strings.TrimSpace(p))
		}
	}
}

// servedPark is what a park the Engine's worker serves cost, the mean of
// budgetRuns: each handed to the Engine as park hands it, for an
// agent that is not running, so the worker reads the fleet as every park
// does, in the fleet's turn, and refuses it, changing nothing. Its ledger
// counts are the worker's, as it measured each Command it served
// (spec.EngineProcess.Served), so a park that reads the whole history again
// shows it; its allocations and calls into C are the Engine's, as
// served's are. A command line's park refuses an agent not running before
// it hands anything on, so the run hands the Command itself.
func servedPark(ctx context.Context, t *testing.T, client engineclient.Client, env map[string]string, roster string) perf.Cost {
	t.Helper()
	digest := plan.Plan{Project: perf.Project, Actions: []plan.Action{{Agent: "agent-001", Do: plan.Park}}}.Digest() // as park's plan reads it
	park := spec.EngineCommand{Command: names.Park, Fleet: perf.Project, File: roster, Plan: digest,
		Args: map[string]string{"agent": "agent-001", "config": parkConfig(t, env), "runtime-home": parkRuntimeHome(t, env)}}
	reading := costDelta(t, engineCost(ctx, t, client), engineCost(ctx, t, client))
	c := perf.Cost{What: perf.CostPark, Runs: budgetRuns, Counts: map[string]float64{}}
	since := time.Now()
	for range budgetRuns {
		before := engineCost(ctx, t, client)
		if a := applied(ctx, t, client, park); a.Declined != "" || a.Code == 0 {
			t.Fatalf("the worker's park of agent-001, not running: %+v, want it refused", a)
		}
		dd := costDelta(t, before, engineCost(ctx, t, client))
		c.Counts[perf.AllocBytes] += max(dd.AllocBytes-reading.AllocBytes, 0) / budgetRuns
		c.Counts[perf.CgoCalls] += max(dd.CgoCalls-reading.CgoCalls, 0) / budgetRuns
	}
	for _, r := range workerServed(ctx, t, client, names.Park, since, budgetRuns) {
		t.Logf("park   ended %s  %6.0f ms  asks %d  lines %d  alloc %d", r.At.Format("15:04:05.000"), r.WallMS, r.LedgerAsks, r.LedgerLines, r.AllocBytes)
		c.Counts[perf.LedgerAsks] += float64(r.LedgerAsks) / budgetRuns
		c.Counts[perf.LedgerLines] += float64(r.LedgerLines) / budgetRuns
	}
	return c
}

// parkConfig is the config folder the binary's runs read under env, as a
// park names it to the worker: skein's folder in the case's
// XDG_CONFIG_HOME, which every case's environment sets absolute.
func parkConfig(t *testing.T, env map[string]string) string {
	t.Helper()
	x := env[clitest.VarConfig]
	if !filepath.IsAbs(x) {
		t.Fatalf("the case's XDG_CONFIG_HOME is %q, not an absolute folder", x)
	}
	return filepath.Join(x, "skein")
}

// parkRuntimeHome is the runtime's home the binary's runs read under env,
// as a park names it to the worker: CLAUDE_CONFIG_DIR where the
// case sets it, else .claude in the case's HOME, which clitest makes the
// case's own where env leaves it unset.
func parkRuntimeHome(t *testing.T, env map[string]string) string {
	t.Helper()
	if h := env[clauderuntime.ConfigDirVar]; h != "" {
		return filepath.Clean(h)
	}
	home := env[clitest.VarHome]
	if home == "" {
		home = clitest.Home(t)
	}
	if !filepath.IsAbs(home) {
		t.Fatalf("the case's HOME is %q, not an absolute folder", home)
	}
	return filepath.Join(home, ".claude")
}

// applied is what the Engine's worker did of m, handed to the Engine and
// waited for within ctx.
func applied(ctx context.Context, t *testing.T, client engineclient.Client, m spec.EngineCommand) spec.EngineApplied {
	t.Helper()
	q, err := client.Apply(ctx, m)
	if err != nil {
		t.Fatalf("the Engine took no %s: %v", m.Command, err)
	}
	for {
		a, done, err := client.Applied(ctx, q.ID, spec.EngineWaitMost)
		if err != nil {
			t.Fatalf("the Engine's answer to %s: %v", m.Command, err)
		}
		if done {
			return a
		}
	}
}

// workerServed waits, within ctx, for the n last commands named command
// the Engine's worker served after since, and returns them.
func workerServed(ctx context.Context, t *testing.T, client engineclient.Client, command string, since time.Time, n int) []spec.EngineRound {
	t.Helper()
	for {
		own, err := client.OwnRun(ctx)
		if err != nil {
			t.Fatalf("the Engine's own run: %v", err)
		}
		var after []spec.EngineRound
		for _, p := range own.Processes {
			for _, r := range p.Served {
				if r.Why == command && r.At.After(since) {
					after = append(after, r)
				}
			}
		}
		if len(after) >= n {
			return after[len(after)-n:]
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the worker told no %d %s commands served after %s: %v", n, command, since.Format(time.RFC3339), ctx.Err())
		case <-time.After(time.Second):
		}
	}
}

// routeKey is a door route by the asker that called it.
type routeKey struct{ route, asker string }

// routeSpent is a route's calls and their time, in all.
type routeSpent struct{ calls, ms float64 }

// engineRoutes is the Engine's door routes, each by asker, read now.
func engineRoutes(ctx context.Context, t *testing.T, client engineclient.Client) map[routeKey]routeSpent {
	t.Helper()
	own, err := client.OwnRun(ctx)
	if err != nil {
		t.Fatalf("the Engine's own run: %v", err)
	}
	out := map[routeKey]routeSpent{}
	for _, r := range own.Routes {
		out[routeKey{r.Route, r.Asker}] = routeSpent{float64(r.Calls), float64(r.Calls) * r.MeanMS}
	}
	return out
}

// logRoutes logs, per run of what's runs, each route's calls and time from
// was to now, the most time first: the readers a command asks the Engine
// for, and the worker's beside it.
func logRoutes(t *testing.T, what string, was, now map[routeKey]routeSpent, runs int) {
	t.Helper()
	type row struct {
		k routeKey
		d routeSpent
	}
	var rows []row
	for k, n := range now {
		if d := (routeSpent{n.calls - was[k].calls, n.ms - was[k].ms}); d.calls > 0 {
			rows = append(rows, row{k, d})
		}
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Compare(b.d.ms, a.d.ms) })
	for _, r := range rows {
		t.Logf("%-6s route %-28s asker %-14s calls %5.1f  ms %8.1f  per run", what, r.k.route, r.k.asker, r.d.calls/float64(runs), r.d.ms/float64(runs))
	}
}

// spent is an Engine's allocations and calls into C, as counts.
type spent struct{ AllocBytes, CgoCalls float64 }

// engineCost is the Engine's own cost since it started, read now.
func engineCost(ctx context.Context, t *testing.T, client engineclient.Client) spec.EngineCost {
	t.Helper()
	own, err := client.OwnRun(ctx)
	if err != nil {
		t.Fatalf("the Engine's own run: %v", err)
	}
	return own.Cost
}

// costDelta is what the Engine spent from before to after.
func costDelta(t *testing.T, before, after spec.EngineCost) spent {
	t.Helper()
	if after.CgoCalls < before.CgoCalls || after.AllocBytes < before.AllocBytes {
		t.Fatalf("the Engine's cost went back: %+v then %+v", before, after)
	}
	return spent{AllocBytes: float64(after.AllocBytes - before.AllocBytes), CgoCalls: float64(after.CgoCalls - before.CgoCalls)}
}

// workerRounds waits, within ctx, for a round the Engine's worker measured
// after since, and returns every one after since it lists.
func workerRounds(ctx context.Context, t *testing.T, client engineclient.Client, since time.Time) []spec.EngineRound {
	t.Helper()
	for {
		own, err := client.OwnRun(ctx)
		if err != nil {
			t.Fatalf("the Engine's own run: %v", err)
		}
		var after []spec.EngineRound
		for _, p := range own.Processes {
			for _, r := range p.Rounds {
				if r.At.After(since) {
					after = append(after, r)
				}
			}
		}
		if len(after) > 0 {
			return after
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the worker told no round after %s: %v", since.Format(time.RFC3339), ctx.Err())
		case <-time.After(time.Second):
		}
	}
}

// alone is the worker's rounds after since that overlap no command it
// served: a round's counts are the process's, so one that ran beside a
// served command counts that command's asks and allocations too. Where
// every round so far overlapped one, it waits for a round after the last
// command ended.
func alone(ctx context.Context, t *testing.T, client engineclient.Client, since time.Time) []spec.EngineRound {
	t.Helper()
	rounds := workerRounds(ctx, t, client, since)
	own, err := client.OwnRun(ctx)
	if err != nil {
		t.Fatalf("the Engine's own run: %v", err)
	}
	var served []spec.EngineRound
	for _, p := range own.Processes {
		served = append(served, p.Served...)
	}
	last := since
	var out []spec.EngineRound
	for _, r := range rounds {
		overlaps := false
		for _, s := range served {
			if s.At.After(last) {
				last = s.At
			}
			if span(r).overlaps(span(s)) {
				overlaps = true
			}
		}
		if overlaps {
			t.Logf("round  ended %s  left out: it ran beside a served command", r.At.Format("15:04:05.000"))
			continue
		}
		out = append(out, r)
	}
	if len(out) > 0 {
		return out
	}
	return workerRounds(ctx, t, client, last)
}

// interval is a round's or a served command's time, from its start to its end.
type interval struct{ from, to time.Time }

// span is r's interval: it ended At, WallMS after it began.
func span(r spec.EngineRound) interval {
	return interval{from: r.At.Add(-time.Duration(r.WallMS * float64(time.Millisecond))), to: r.At}
}

// overlaps is whether i and j share any time.
func (i interval) overlaps(j interval) bool { return i.from.Before(j.to) && j.from.Before(i.to) }

// copyFile copies from to to, its folder made.
func copyFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
