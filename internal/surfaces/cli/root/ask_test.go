package root

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/birdtable/go-proc/load"

	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
	"github.com/birdtable/skein/internal/kernel/spec/launchfake"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/ask"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// roster is a fleet folder's skein.toml, for the commands that read one.
const roster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
hub = { kind = "lead", repo = "me/acme" }
builder = { kind = "builder", reports_to = "hub", repo = "me/acme" }
`

// asked runs argv in a fresh tree, in a fresh folder holding roster where
// it is not "", as a person who answers every question with yes or with
// no; it returns the questions asked and whether skein.toml is there after.
func asked(t *testing.T, yes bool, roster string, argv ...string) ([]string, bool) {
	t.Helper()
	return askedAfter(t, yes, roster, reachLine{}, argv...)
}

// askedAfter is asked, after running each line of r.before with --apply.
// The agents' clones are made only for a line that reads them: each is
// two trees copied, most of what a case cost.
func askedAfter(t *testing.T, yes bool, roster string, r reachLine, argv ...string) ([]string, bool) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for _, k := range []string{"XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "HOME", "CLAUDE_CONFIG_DIR", "SKEIN_FAKE_TMUX_DIR", "SKEIN_FAKE_LAUNCHCTL_DIR"} {
		t.Setenv(k, t.TempDir())
	}
	if roster != "" {
		if err := os.WriteFile(filepath.Join(dir, "skein.toml"), []byte(roster), 0o600); err != nil {
			t.Fatal(err)
		}
		agents := filepath.Join(os.Getenv("XDG_DATA_HOME"), "skein", "acme", "agents")
		for _, a := range []string{"hub", "builder"} {
			if r.pushed {
				clitest.Pushed(t, filepath.Join(agents, a))
			}
		}
	}
	was := cmd.EngineDoor
	defer func() { cmd.EngineDoor = was }()
	if slices.ContainsFunc(r.before, func(line []string) bool { return slices.Contains(line, "--watch") }) {
		kept := &keptEngine{} // the fleet is handed to it, and down takes it off
		cmd.EngineDoor = func(string) spec.EngineDoor { return kept }
	}
	agent := os.Getenv("SKEIN_AGENT")
	t.Setenv("SKEIN_AGENT", "") // the set-up is a person's: an agent's session may not load the Engine
	for _, line := range r.before {
		tree := newRoot("", "")
		tree.SetArgs(line)
		ui.Died = ""
		if err := tree.Execute(); err != nil {
			t.Fatalf("%v: %v%s", line, err, timedOut())
		}
	}
	t.Setenv("SKEIN_AGENT", agent)
	if r.door != nil {
		cmd.EngineDoor = func(string) spec.EngineDoor { return r.door }
	}
	p := &ask.Person{Yes: func(string) bool { return yes }}
	atTerminal(t, p)
	tree := newRoot("", "")
	tree.SetArgs(argv)
	tree.SetOut(new(strings.Builder))
	ui.Died = ""
	// What was asked and written is the test; a fake that does not answer in time is
	// a timeout, said as one with the load it happened at.
	err := tree.Execute()
	if err != nil && timedOut() != "" {
		t.Errorf("%v: %v%s", argv, err, timedOut())
	}
	_, serr := os.Stat(filepath.Join(dir, "skein.toml"))
	return p.Asked(), serr == nil
}

// at a terminal a dry run that ends on its --apply line asks
// "Apply?", and a yes runs that line, so a person never retypes it; a no
// leaves the dry run as it was. In an agent's session nothing is asked, as
// off a terminal, and the dry run ends as before.
//
// What it costs when this fails: a person reads the plan and retypes it with
// --apply; or an agent's skein waits on a question nobody will answer.
func TestADryRunAsksToApplyOnlyAPerson(t *testing.T) {
	t.Setenv("SKEIN_AGENT", "")
	if qs, wrote := asked(t, true, "", "init", "--project", "acme", "--repo", "me/acme", "--team", "1"); !slices.Equal(qs, []string{"apply"}) || !wrote {
		t.Errorf("a yes: asked %v, wrote %v", qs, wrote)
	}
	if qs, wrote := asked(t, false, "", "init", "--project", "acme", "--repo", "me/acme", "--team", "1"); len(qs) != 1 || wrote {
		t.Errorf("a no: asked %v, wrote %v", qs, wrote)
	}
	if qs, wrote := asked(t, true, "", "init", "--project", "acme", "--repo", "me/acme", "--team", "1", "--apply"); len(qs) != 0 || !wrote {
		t.Errorf("--apply: asked %v, wrote %v", qs, wrote)
	}
	t.Setenv("SKEIN_AGENT", "builder")
	if qs, wrote := asked(t, true, "", "init", "--project", "acme", "--repo", "me/acme", "--team", "1"); len(qs) != 0 || wrote {
		t.Errorf("in an agent's session: asked %v, wrote %v", qs, wrote)
	}
}

// reach is, for each command that takes --apply, by its path under the
// root or else its name, a line that reaches its dry run in a folder
// holding roster, with the fake claude and tmux, and the lines to run
// first with --apply. A command whose dry run can't be reached there says
// why instead.
var reach = map[string]reachLine{
	"add":             {args: []string{"builder-9", "--kind", "builder"}},
	"team":            {args: []string{"core"}},
	"remove":          {args: []string{"builder"}},
	"rename":          {args: []string{"builder", "fixer-1"}},
	"setup":           {},
	"up":              {},
	"start":           {args: []string{"hub"}, pushed: true},
	"send":            {args: []string{"hub", "rebase on main"}, pushed: true},
	"stop":            {before: [][]string{{"up", "--apply"}}, args: []string{"hub"}, pushed: true},
	"park":            {before: [][]string{{"up", "--apply"}}, args: []string{"hub"}, pushed: true},
	"release":         {before: [][]string{{"up", "--apply"}, {"send", "hub", "rebase on main", "--apply"}}, args: []string{"hub"}, pushed: true},
	"run":             {args: []string{"lead", "a task"}},
	"backup":          {args: []string{"--to", "backups"}},
	"export":          {args: []string{"acme", "--name", "before-move"}},
	"down":            {before: [][]string{{"up", "--apply", "--watch"}}, pushed: true},
	"projects add":    {args: []string{"acme", "skein.toml"}},
	"projects forget": {before: [][]string{{"projects", "add", "acme", "skein.toml", "--apply"}}, args: []string{"acme"}},
	"restore":         {args: []string{"--from", "backups"}},
	"init":            {why: "refuses a folder with a roster: TestADryRunAsksToApplyOnlyAPerson, TestInitAsksWhatNoFlagGave"},
	"adopt":           {why: "needs a Claude session skein did not start"},
	"assign":          {why: "not built"},
	"prune":           {why: "its dry run asks Apply? only when something may go, and this roster's state holds nothing: TestPruneDeletesOnlyOnApply holds the dry run and the apply"},
	"engine start":    {before: [][]string{{"up", "--apply", "--watch"}}, pushed: true, door: fakeEngine{down: true}},
	"engine enable":   {why: "its write is not built, so it makes no plan: TestEngineEnableAndDisableNeverStartOrStopTheEngine"},
	"engine disable":  {why: "as engine enable"},
	"engine stop":     {door: fakeEngine{}},
	"engine restart":  {before: [][]string{{"up", "--apply", "--watch"}}, pushed: true, door: fakeEngine{}},
	"engine worker":   {why: "the Engine's own, never a person's: without --apply it is refused and asks nothing: TestTheEngineWorkerRunsItsFleetsRounds"},
	"log now":         {why: "only an agent writes a NOW line: with no agent it is refused and asks nothing: TestANowLineIsNeverWrittenByTheCommandItself"},
	"warm":            {why: "only an agent's worktree has a setup step: with no agent it refuses and asks nothing: TestWarmMakesAWorktreesSetupOutputsOnlyOnApply holds the plan and the apply"},
	"job stop":        {why: "its plan asks Apply? only over a held run, and this roster's machine holds no job: TestJobStopEndsAnAgentsOwnRunAndAPersonsAnyAfterThePlan holds the plan through the binary"},
}

// reachLine is one command's line in reach.
type reachLine struct {
	before [][]string
	args   []string
	why    string
	// pushed is whether it or a line of before reads the agents' clones:
	// a dry run that reads them, or an up --apply first. A line without it
	// gets none, as each is two trees copied, most of what a case costs.
	pushed bool
	// door is the Engine's socket as the command finds it, after before's
	// lines: none is wired where it is nil.
	door spec.EngineDoor
}

// fakeEngine is the socket of an Engine that owns no fleet, or with down one
// that takes no call. It has nothing but Up and Fleets: a dry run that asks
// it more panics.
type fakeEngine struct {
	spec.EngineDoor
	down bool
}

func (f fakeEngine) Up(context.Context) error {
	if f.down {
		return spec.ErrEngineDown
	}
	return nil
}

func (f fakeEngine) Fleets(ctx context.Context) (spec.EngineFleets, error) {
	return spec.EngineFleets{}, f.Up(ctx)
}

// keptEngine is an Engine that keeps the fleets handed to it, as up
// --apply --watch hands one over and down takes it off. It answers from
// the first wait for it on, as launchd's starts once its unit is loaded.
type keptEngine struct {
	spec.EngineDoor
	mu        sync.Mutex
	answering bool
	owned     []spec.EngineFleet
}

func (k *keptEngine) Up(context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.answering {
		return spec.ErrEngineDown
	}
	return nil
}

func (k *keptEngine) Await(context.Context, time.Time) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.answering = true
	return nil
}

func (k *keptEngine) Fleets(ctx context.Context) (spec.EngineFleets, error) {
	if err := k.Up(ctx); err != nil {
		return spec.EngineFleets{}, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return spec.EngineFleets{Fleets: slices.Clone(k.owned)}, nil
}

func (k *keptEngine) Own(ctx context.Context, f spec.Fleet) (spec.EngineFleets, error) {
	k.mu.Lock()
	k.owned = slices.DeleteFunc(k.owned, func(o spec.EngineFleet) bool { return o.Name == f.Name })
	k.owned = append(k.owned, spec.EngineFleet{Name: f.Name, File: f.File, Env: f.Env})
	k.mu.Unlock()
	return k.Fleets(ctx)
}

func (k *keptEngine) LetGo(ctx context.Context, name string) (spec.EngineFleets, error) {
	k.mu.Lock()
	k.owned = slices.DeleteFunc(k.owned, func(o spec.EngineFleet) bool { return o.Name == name })
	k.mu.Unlock()
	return k.Fleets(ctx)
}

// besideEngine puts a stand-in for skein-engine in dir and makes it the
// Engine's program of every skein this process runs as, there to run.
func besideEngine(t *testing.T, dir string) {
	t.Helper()
	p := filepath.Join(dir, "skein-engine")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	was, ran := cmd.EngineBeside, cmd.Runnable
	t.Cleanup(func() { cmd.EngineBeside, cmd.Runnable = was, ran })
	cmd.EngineBeside = func(string) string { return p }
	cmd.Runnable = func(q string) bool { return q == p }
}

// heldNothing is an Engine that owns no fleet, so backup's dry run has the
// machine's database to name. It has no Backup: a dry run that makes one
// panics.
type heldNothing struct{ spec.EngineBackups }

// Last answers one backup of acme's database, for restore's dry run to name.
func (heldNothing) Last(context.Context, string) ([]spec.DatabaseBackup, error) {
	return []spec.DatabaseBackup{{Database: "fleet-acme", Path: "/backups/fleet-acme", Taken: time.Unix(1, 0)}}, nil
}

// noRestore has no Restore, so a dry run that restores panics, and a ledger
// of no line.
type noRestore struct{ spec.EngineRestores }

func (noRestore) Ledger(context.Context, string, string, io.Writer) error { return nil }

func (noRestore) LedgerAfter(context.Context, string, string, uint64, io.Writer) error { return nil }

func (heldNothing) Held(context.Context) (spec.EngineFleets, error) { return spec.EngineFleets{}, nil }

// offMacOS is the line of down, engine start and engine restart where launchd runs no watch:
// there up --apply --watch is the watch itself, run until interrupted, as it
// hung a Linux run, and with no unit none of them asks anything.
var offMacOS = reachLine{why: "launchd runs no watch off macOS, and up --apply --watch would be the watch, run until stopped"}

// reachFor is c's line in reach, by its path or else its name, and
// offMacOS for those three where launchd runs no watch.
func reachFor(c *cobra.Command) (reachLine, bool) {
	path := strings.TrimPrefix(c.CommandPath(), c.Root().Name()+" ")
	if (path == "down" || path == "engine start" || path == "engine restart") && goruntime.GOOS != "darwin" { //nolint:forbidigo // which lines a test can reach is the system's: launchd is macOS's
		return offMacOS, true
	}
	r, ok := reach[path]
	if !ok {
		r, ok = reach[c.Name()]
	}
	return r, ok
}

// no command that takes --apply asks anything in an agent's session,
// though each one asks there for a person; and a yes to a dry run runs the
// line it printed: the same command, its arguments and flags, with --apply.
//
// What it costs when this fails: one command asks where the rest don't,
// and the agent that runs it hangs.
func TestNoCommandAsksInAnAgentsSession(t *testing.T) {
	t.Setenv("SKEIN_SEND_WAIT", "0") // send to a held agent would wait for a hook no test runs
	// The fake tmux is a program, which a loaded machine can hold past the
	// 10 s of the machine's own tmux while it does nothing wrong: this walks every
	// command with --apply through it, and failed on that limit at load 18.
	// A hang still fails, at the minute the acceptance suite gives it.
	t.Setenv("SKEIN_TMUX_TIMEOUT", "60s")
	// up's R4 reads the machine's disk and memory, and a machine 17 GiB under the
	// disk floor refuses the start the walk means to reach (send then exits 5): the
	// walk hands it a machine with room, as docs/testing.md has every test do.
	wasInfo := cmd.MachineInfo
	t.Cleanup(func() { cmd.MachineInfo = wasInfo })
	cmd.MachineInfo = func(string) machine.Info {
		avail, free := int64(64<<30), int64(500<<30)
		return machine.Info{RAM: 128 << 30, Available: &avail, Pressure: machine.PressureNormal, Disk: spec.DiskReading{Path: "/state", Free: &free}}
	}
	dir := t.TempDir()
	t.Setenv("SKEIN_TMUX", standin.Place(t, dir, "tmux"))
	t.Setenv("SKEIN_LAUNCHCTL", standin.Place(t, dir, "launchctl"))
	besideEngine(t, dir) // down's up --apply --watch needs the Engine's program
	was := cmd.EngineBackups
	t.Cleanup(func() { cmd.EngineBackups = was })
	cmd.EngineBackups = func(string) spec.EngineBackups { return heldNothing{} }
	restores, ledgers := cmd.EngineRestores, cmd.EngineLedger
	t.Cleanup(func() { cmd.EngineRestores, cmd.EngineLedger = restores, ledgers })
	cmd.EngineRestores = func(string) spec.EngineRestores { return noRestore{} }
	cmd.EngineLedger = func(string) spec.EngineLedger { return noRestore{} }
	launches, rows := cmd.EngineLaunches, &launchfake.Launches{} // send and park read the launched session from the fleet's database
	t.Cleanup(func() { cmd.EngineLaunches = launches })
	cmd.EngineLaunches = func(string) spec.LaunchRows { return rows }
	spec.RegisterHolds(holdfake.At) // stop and park hold agents as rows of the fleet's database
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			walk(sub)
		}
		if c.Flags().Lookup("apply") == nil {
			return
		}
		r, ok := reachFor(c)
		if !ok {
			t.Errorf("%s takes --apply and has no line in reach", c.CommandPath())
		}
		argv := strings.Fields(c.CommandPath())[1:]
		argv = append(argv, r.args...)
		t.Setenv("SKEIN_AGENT", "")
		if qs, _ := askedAfter(t, false, roster, r, argv...); r.why == "" && (len(qs) == 0 || qs[len(qs)-1] != "apply") {
			t.Errorf("%s asked %v of a person, and not Apply? last, so its dry run was not reached", c.CommandPath(), qs)
		}
		t.Setenv("SKEIN_AGENT", "builder")
		if qs, _ := askedAfter(t, true, roster, r, argv...); len(qs) != 0 {
			t.Errorf("%s asked %v in an agent's session", c.CommandPath(), qs)
		}
	}
	walk(newRoot("", ""))

	// #203's picker: with several projects registered and no roster here,
	// a command that reaches for one asks which of a person, and bare
	// skein asks it before its menu; in an agent's session neither asks.
	for _, agent := range []string{"", "builder"} {
		for _, argv := range [][]string{{"status"}, {}} {
			want := []string{"Which project?"}
			if len(argv) == 0 {
				want = append(want, "What would you like to do?")
			}
			if agent != "" {
				want = nil
			}
			if qs := pickerAsks(t, agent, argv...); !slices.Equal(qs, want) {
				t.Errorf("skein %v with SKEIN_AGENT=%q asked %v, want %v", argv, agent, qs, want)
			}
		}
	}

	c, _, _ := newRoot("", "").Find([]string{"stop"})
	_ = c.Flags().Parse([]string{"--wait", "1m"}) //nolint:errcheck // the test's own flags
	if got := strings.Join(applyArgs(c, []string{"builder"}), " "); got != "stop builder --wait 1m0s --apply" {
		t.Errorf("the line a yes runs: %q", got)
	}
}

// pickerAsks runs argv as agent ("" for a person), in a folder with no
// roster and two projects registered, answering no to every yes or no,
// zeta to which project and quit to the menu (a pick can't be backed out of
// as lines), and returns what it asked.
func pickerAsks(t *testing.T, agent string, argv ...string) []string {
	t.Helper()
	t.Setenv("SKEIN_AGENT", agent)
	t.Chdir(t.TempDir())
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	for _, n := range []string{"acme", "zeta"} {
		if _, err := registry.Register(paths.Dirs{State: filepath.Join(state, "skein")}, n, filepath.Join(state, n, "skein.toml"), time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	p := &ask.Person{Reply: func(title string) (string, bool) {
		got, ok := map[string]string{"Which project?": "zeta", "What would you like to do?": "quit"}[title]
		return got, ok
	}}
	atTerminal(t, p)
	tree := newRoot("", "")
	tree.SetArgs(argv)
	tree.SetOut(new(strings.Builder))
	_ = tree.Execute() //nolint:errcheck // what was asked is the test
	return p.Asked()
}

// every row the menu offers is a command in the tree, under the name
// package names gives it, so a rename or a removal can't leave a row that
// runs nothing.
func TestTheMenuOffersOnlyCommands(t *testing.T) {
	tree := newRoot("", "")
	for _, name := range cmd.MenuNames() {
		if c, _, err := tree.Find([]string{name}); err != nil || c == tree || c.Name() != name {
			t.Errorf("the menu offers %s, which is no command", name)
		}
	}
}

// loadNow is the one-minute load for a failure message, or says it is unread (R5).
func loadNow() string {
	if l, err := load.Read(); err == nil {
		return fmt.Sprintf("load %.1f", l.One)
	}
	return "load unread"
}

// timedOut says a command's failure was a fake that did not answer in time, and at what
// load, or is empty when it was something else.
func timedOut() string {
	if !strings.Contains(ui.Died, "did not answer in") {
		return ""
	}
	return ": " + ui.Died + ", at " + loadNow()
}
