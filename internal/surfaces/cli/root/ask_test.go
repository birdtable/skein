package root

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/birdtable/go-gitrun/gitenv/gittest"
	"github.com/birdtable/go-proc/load"

	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
	"github.com/birdtable/skein/internal/kernel/spec/launchfake"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/ask"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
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

// askedAfter is asked, after running each line of r.before.
// The agents' clones are made only for a line that reads them: each is
// two trees copied, most of what a case cost.
func askedAfter(t *testing.T, yes bool, roster string, r reachLine, argv ...string) ([]string, bool) {
	t.Helper()
	ownRun(t)
	dir := t.TempDir()
	t.Chdir(dir)
	for _, k := range []string{"XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA", "HOME", "CLAUDE_CONFIG_DIR", "SKEIN_FAKE_TMUX_DIR", "SKEIN_FAKE_LAUNCHCTL_DIR", "SKEIN_FAKE_SYSTEMCTL_DIR"} {
		t.Setenv(k, t.TempDir())
	}
	// Windows' home is USERPROFILE. git reaches no github.com: a start's access check asks an empty folder.
	home := os.Getenv("HOME")
	isolate.Home(t, home)
	gittest.Rewrite(t, home, filepath.Join(home, "no-remote")+"/", "https://github.com/")
	if roster != "" {
		if err := os.WriteFile(filepath.Join(dir, "skein.toml"), []byte(roster), 0o600); err != nil {
			t.Fatal(err)
		}
		d, unread := cmd.FoldersOrUnread()
		if unread != "" {
			t.Fatal(unread)
		}
		for _, a := range []string{"hub", "builder"} {
			if r.pushed {
				// where skein looks, which is not XDG_DATA_HOME on Windows
				clone, err := d.AgentDir("acme", "", a, "")
				if err != nil {
					t.Fatal(err)
				}
				clitest.Pushed(t, clone)
			}
		}
	}
	was := cmd.EngineDoor
	defer func() { cmd.EngineDoor = was }()
	agent := os.Getenv("SKEIN_AGENT")
	t.Setenv("SKEIN_AGENT", "") // the set-up is a person's: an agent's session may not load the Engine
	for _, line := range r.before {
		tree := newRoot("", "")
		tree.SetArgs(line)
		ui.Died.Store(nil)
		if err := tree.Execute(); err != nil {
			t.Fatalf("%v: %v%s%s", line, err, timedOut(), diedOf())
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
	ui.Died.Store(nil)
	// What was asked and written is the test; a fake that does not answer in time is
	// a timeout, said as one with the load it happened at.
	err := tree.Execute()
	if err != nil && timedOut() != "" {
		t.Errorf("%v: %v%s", argv, err, timedOut())
	}
	_, serr := os.Stat(filepath.Join(dir, "skein.toml"))
	askedErr = err
	return p.Asked(), serr == nil
}

// askedErr is how the last line askedAfter ran ended.
var askedErr error //nolint:gochecknoglobals // one serial test's line at a time

// init acts when it is typed and asks nothing it was told, of a person or an
// agent; --apply is refused, and writes nothing.
//
// What it costs when this fails: a person answers "Apply?" to every command,
// or an agent's skein waits on a question nobody will answer.
func TestACommandActsWithNoQuestion(t *testing.T) { //nolint:paralleltest // serial: it runs the tree on the one session
	line := []string{"fleet", "init", "--name", "acme", "--repo", "me/acme", "--agents", "1"}
	for _, c := range []struct {
		agent string
		more  []string
		wrote bool
	}{{"", nil, true}, {"", []string{"--dry-run"}, false}, {"", []string{"--apply"}, false}, {"builder", nil, true}, {"builder", []string{"--dry-run"}, false}, {"builder", []string{"--apply"}, false}} {
		t.Setenv("SKEIN_AGENT", c.agent)
		if qs, wrote := asked(t, false, "", append(slices.Clone(line), c.more...)...); len(qs) != 0 || wrote != c.wrote {
			t.Errorf("SKEIN_AGENT=%q init %v: asked %v, wrote %v, want %v", c.agent, c.more, qs, wrote, c.wrote)
		}
	}
}

// With no flag the new fleet is named for the folder it is made in, and its
// repo is me/ and that name.
//
// What it costs when this fails: the first command a new person types is
// refused for a name they were never asked for.
func TestAFleetIsNamedForItsFolder(t *testing.T) {
	dir := filepath.Join(isolate.TempDir(t), "acme-site")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	ownState(t)
	t.Setenv("SKEIN_AGENT", "")
	out, errOut, code := runStreams(t, []string{"fleet", "init"})
	b, err := os.ReadFile("skein.toml")
	if code != 0 || err != nil || !strings.Contains(string(b), `fleet    = "acme-site"`) || !strings.Contains(string(b), `repo = "me/acme-site"`) {
		t.Errorf("exit %d, %v, wrote:\n%s\n%s%s", code, err, b, out, errOut)
	}
}

// reach is, for each command that acts, by its path under the root, a line
// that reaches its dry run in a folder holding roster, with the fake claude
// and tmux, and the lines to run first. A command whose dry run can't be
// reached there says why instead.
var reach = map[string]reachLine{
	"agent add":      {args: []string{"builder-9", "--kind", "builder"}},
	"team update":    {args: []string{"core"}},
	"agent remove":   {args: []string{"builder"}},
	"agent rename":   {args: []string{"builder", "fixer-1"}},
	"agent update":   {args: []string{"builder", "--lead", "operator"}},
	"fleet init":     {},
	"fleet start":    {},
	"agent start":    {args: []string{"hub"}, pushed: true},
	"agent send":     {args: []string{"hub", "rebase on main"}, pushed: true},
	"agent stop":     {before: [][]string{{"fleet", "start"}}, args: []string{"hub"}, pushed: true},
	"agent pause":    {before: [][]string{{"fleet", "start"}}, args: []string{"hub"}, pushed: true},
	"agent run":      {args: []string{"lead", "a task"}},
	"data backup":    {args: []string{"--to", "backups"}},
	"data export":    {before: [][]string{{"fleet", "init"}}, args: []string{"--fleet", "acme", "--to", "exports"}},
	"fleet stop":     {before: [][]string{{"fleet", "start"}}, pushed: true},
	"fleet remove":   {before: [][]string{{"fleet", "init"}}, args: []string{"acme"}},
	"agent import":   {args: []string{"6f1c2a9e", "--as", "web", "--kind", "builder"}, why: "needs a Claude session skein did not start"},
	"assign":         {args: []string{"builder", "41"}, why: "not built"},
	"prune":          {},
	"engine start":   {door: fakeEngine{down: true}},
	"engine enable":  {why: "its plan turns on the machine's login service: TestEngineEnableAndDisableNeverStartOrStopTheEngine"},
	"engine disable": {why: "as engine enable"},
	"engine stop":    {door: fakeEngine{}},
	"engine restart": {door: fakeEngine{}},
	"engine profile": {why: "only a running Engine takes its ask: TestEngineProfile holds that a dry run asks nothing"},
	"log now":        {args: []string{"proved a tree"}, why: "only an agent writes a NOW line: TestANowLineIsNeverWrittenByTheCommandItself"},
	"warm":           {why: "only an agent's worktree has a setup step: TestWarmMakesAWorktreesSetupOutputsOnlyOnApply"},
	"job stop":       {why: "this roster's machine declares no job: TestJobStopEndsAnAgentsOwnRunAndAPersonsAnyAfterThePlan holds it through the binary"},
}

// reachLine is one command's line in reach.
type reachLine struct {
	before [][]string
	args   []string
	why    string
	// pushed is whether it or a line of before reads the agents' clones:
	// a dry run that reads them, or an up first. A line without it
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

// reachFor is c's line in reach, by its path.
func reachFor(c *cobra.Command) (reachLine, bool) {
	path := strings.TrimPrefix(c.CommandPath(), c.Root().Name()+" ")
	r, ok := reach[path]
	return r, ok
}

// A dry run of any command that acts asks nothing, of a person or an agent,
// and a person's ends 0: the plan could be made, whatever it found.
//
// What it costs when this fails: "Apply?" is back on one command, an agent
// that runs it hangs, or a script reads a plan with work in it as a failure.
func TestADryRunAsksNothingAndEndsDone(t *testing.T) {
	t.Setenv("SKEIN_SEND_WAIT", "0") // send to a held agent would wait for a hook no test runs
	// The fake tmux is a program, which a loaded machine can hold past the
	// 10 s of the machine's own tmux while it does nothing wrong: this walks every
	// command that acts through it, and failed on that limit at load 18.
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
	t.Setenv("SKEIN_SYSTEMCTL", standin.Place(t, dir, "systemctl"))
	besideEngine(t, dir) // engine start's plan needs the Engine's program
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
	for _, c := range acting(t) {
		r, _ := reachFor(c)
		if r.why != "" {
			continue
		}
		argv := append(append(strings.Fields(c.CommandPath())[1:], r.args...), "--dry-run")
		for _, agent := range []string{"", "builder"} {
			t.Run(strings.Join(argv, " ")+" as "+cmp.Or(agent, "a person"), func(t *testing.T) {
				t.Setenv("SKEIN_AGENT", agent)
				qs, _ := askedAfter(t, true, roster, r, argv...)
				// some of them are a person's, or an agent's own tree's: refused is no plan
				if len(qs) != 0 || agent == "" && askedErr != nil {
					t.Errorf("asked %v and ended %v%s", qs, askedErr, diedOf())
				}
			})
		}
	}

	// #203's picker: with several projects registered and no roster here,
	// a command that reaches for one asks which of a person, and bare
	// skein, whose app shows every fleet, asks nothing; in an agent's
	// session neither asks.
	for _, agent := range []string{"", "builder"} {
		for _, argv := range [][]string{{"fleet", "show"}, {}} {
			want := []string{"Which fleet?"}
			if agent != "" || len(argv) == 0 {
				want = nil
			}
			if qs := pickerAsks(t, agent, argv...); !slices.Equal(qs, want) {
				t.Errorf("skein %v with SKEIN_AGENT=%q asked %v, want %v", argv, agent, qs, want)
			}
		}
	}

	c, _, _ := newRoot("", "").Find([]string{"agent", "stop"})
	_ = c.Flags().Parse([]string{"--wait", "1m"}) //nolint:errcheck // the test's own flags
	if got := strings.Join(typedArgs(c, []string{"builder"}), " "); got != "agent stop builder --wait 1m0s" {
		t.Errorf("the line as typed: %q", got)
	}
}

// reads is every command that changes nothing, or that asks for a word typed
// out before it does: what a command added to the tree must be in, or in reach.
//
//nolint:gochecknoglobals // a fixed list, read only
var reads = func() map[string]bool {
	m := map[string]bool{}
	for _, path := range []string{
		"skein", // bare, it opens the app
		"agent", "agent attach", "agent brief", "agent diff", "agent list", "agent show",
		"ci wait", "completion bash", "completion fish", "completion powershell", "completion zsh", "confine",
		"data", "doctor", "engine", "engine logs", "engine status",
		"fleet", "fleet check", "fleet history", "fleet list", "fleet report", "fleet show", "fleet usage",
		"forge", "help", "hook", "hook claude", "job", "job history", "job wait",
		"kind", "kind list", "kind show", "open", "proven", "team", "team list", "team show", "version",
		"data restore", // it writes, on the backup's name typed out or --yes
	} {
		m[path] = true
	}
	return m
}()

// isRetired is whether c is a name 0.6 retires, which is refused.
func isRetired(c *cobra.Command, path string) bool {
	return c.Hidden && slices.ContainsFunc(retired.All(), func(r retired.Name) bool {
		return r.Kind == retired.Command && (r.Old == path || strings.HasPrefix(r.Old, path+" "))
	})
}

// acting is every command of the tree that acts, each one in reach. A command
// in neither reach nor reads fails the test.
func acting(t *testing.T) []*cobra.Command {
	t.Helper()
	var out []*cobra.Command
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			walk(sub)
		}
		path := strings.TrimPrefix(c.CommandPath(), "skein ")
		_, acts := reach[path]
		read := reads[path]
		switch {
		case !c.Runnable() || isRetired(c, path):
		case acts == read:
			t.Errorf("%s is in %s: say in one of them whether it acts", c.CommandPath(), map[bool]string{true: "both reach and reads", false: "neither reach nor reads"}[acts])
		case acts:
			out = append(out, c)
		}
	}
	walk(newRoot("", ""))
	return out
}

// --apply is refused by every command that acts, of a person and an agent
// alike, as a usage error that says what to type, and nothing runs: with
// --yes or --dry-run beside it, and as --apply=false too.
//
// What it costs when this fails: a stale script or card goes on acting as if
// the word still meant something, or fails with no fix in the answer.
func TestApplyIsRefused(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_AGENT
	cmds := acting(t)
	if len(cmds) != len(reach) {
		t.Errorf("%d commands act, and reach has %d", len(cmds), len(reach))
	}
	const want = "--apply is gone: the command acts without it, and --dry-run previews. Nothing ran"
	for _, c := range cmds {
		argv := append(strings.Fields(c.CommandPath())[1:], reach[strings.TrimPrefix(c.CommandPath(), "skein ")].args...)
		for _, more := range [][]string{{"--apply"}, {"--yes", "--apply"}, {"--dry-run", "--apply"}, {"--apply=false"}} {
			line := append(append(slices.Clone(argv), more...), "--file", "no-such-roster.toml")
			for _, agent := range []string{"", "builder"} {
				t.Setenv("SKEIN_AGENT", agent)
				out, errOut, code := runStreams(t, line)
				if code != 2 || !strings.Contains(out+errOut, want) || !strings.Contains(errOut, "reason: renamed") {
					t.Errorf("SKEIN_AGENT=%q skein %v: exit %d, want 2 and %q\n%s%s", agent, line, code, want, out, errOut)
				}
			}
		}
	}
}

// --yes and -y reach the two commands that ask for a word typed out, as the
// answer given in advance: engine stop takes it, and data restore refuses it
// beside --json, the plan's form.
//
// What it costs when this fails: a script that said yes is asked again, and
// ends on needs_yes at every run.
func TestYesReachesTheCommandsThatAskForAWord(t *testing.T) {
	t.Setenv("SKEIN_AGENT", "")
	was, backups, restores, ledger := stopEngine, cmd.EngineBackups, cmd.EngineRestores, cmd.EngineLedger
	t.Cleanup(func() {
		stopEngine, cmd.EngineBackups, cmd.EngineRestores, cmd.EngineLedger = was, backups, restores, ledger
	})
	cmd.EngineBackups = func(string) spec.EngineBackups { return heldNothing{} }
	cmd.EngineRestores = func(string) spec.EngineRestores { return noRestore{} }
	cmd.EngineLedger = func(string) spec.EngineLedger { return noRestore{} }
	var got cmd.EngineStopOptions
	stopEngine = func(_ context.Context, _ paths.Dirs, o cmd.EngineStopOptions) int { got = o; return 0 }
	for flag, want := range map[string]bool{"--yes": true, "-y": true, "--no-input": false} {
		if _, errOut, code := runStreams(t, []string{"engine", "stop", "--with-agents", flag}); code != 0 || got.Yes != want || !got.WithAgents {
			t.Errorf("engine stop --with-agents %s: exit %d, told %+v, want yes %t\n%s", flag, code, got, want, errOut)
		}
		if !want {
			continue // data restore would go on to wake an Engine
		}
		if _, errOut, code := runStreams(t, []string{"data", "restore", "--machine-db", "--from", isolate.TempDir(t), "--json", flag}); code != 2 || !strings.Contains(errOut, "drop --yes") {
			t.Errorf("data restore --json %s: exit %d, want its --yes refused beside the plan's form\n%s", flag, code, errOut)
		}
	}
}

// Three commands ask before they act, by their mark, and with data restore
// and engine stop --with-agents, which ask for a word typed out, no other
// does. A no leaves everything as it was, a yes does it, and --yes asks
// nothing.
//
// What it costs when this fails: an agent is taken out of the roster on one
// keystroke, or a command that never deletes asks.
func TestThreeCommandsAskYesOrNo(t *testing.T) {
	var marked []string
	for _, c := range acting(t) {
		if c.Annotations[annotationAsks] != "" {
			marked = append(marked, strings.TrimPrefix(c.CommandPath(), "skein "))
		}
	}
	slices.Sort(marked)
	if want := []string{"agent remove", "fleet remove", "prune"}; !slices.Equal(marked, want) {
		t.Errorf("these ask yes or no: %v, want %v", marked, want)
	}
	t.Setenv("SKEIN_AGENT", "")
	for _, c := range []struct {
		yes   bool
		more  []string
		asks  []string
		stays bool
	}{
		{false, nil, []string{"take builder out of the roster"}, true},
		{true, nil, []string{"take builder out of the roster"}, false},
		{false, []string{"--yes"}, nil, false},
		{false, []string{"-y"}, nil, false},
		{true, []string{"--dry-run"}, nil, true},
	} {
		qs, _ := asked(t, c.yes, roster, append([]string{"agent", "remove", "builder"}, c.more...)...)
		body, err := os.ReadFile("skein.toml")
		if err != nil {
			t.Fatal(err)
		}
		if stays := strings.Contains(string(body), "builder = {"); !slices.Equal(qs, c.asks) || stays != c.stays || askedErr != nil {
			t.Errorf("remove %v, answered %t: asked %v, want %v; builder stays %t, want %t; ended %v", c.more, c.yes, qs, c.asks, stays, c.stays, askedErr)
		}
	}
}

// ownState is a state folder of t's own, so a fleet t registers is in no later
// test's registry: the package's tests share one otherwise.
func ownState(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", state) // where Windows keeps it
	return state
}

// pickerAsks runs argv as agent ("" for a person), in a folder with no
// roster and two projects registered, answering no to every yes or no,
// zeta to which project, and returns what it asked.
func pickerAsks(t *testing.T, agent string, argv ...string) []string {
	t.Helper()
	ownRun(t)
	t.Setenv("SKEIN_AGENT", agent)
	t.Chdir(t.TempDir())
	state := ownState(t)
	d, unread := cmd.FoldersOrUnread()
	if unread != "" {
		t.Fatal(unread)
	}
	for _, n := range []string{"acme", "zeta"} {
		projectfake.Add(t, d.State, n, filepath.Join(state, n, "skein.toml"))
	}
	p := &ask.Person{Reply: func(title string) (string, bool) {
		got, ok := map[string]string{"Which fleet?": "zeta"}[title]
		return got, ok
	}}
	atTerminal(t, p)
	tree := newRoot("", "")
	tree.SetArgs(argv)
	tree.SetOut(new(strings.Builder))
	_ = tree.Execute() //nolint:errcheck // what was asked is the test
	return p.Asked()
}

// loadNow is the one-minute load for a failure message, or says it is unread (R5).
func loadNow() string {
	if l, err := load.Read(); err == nil {
		return fmt.Sprintf("load %.1f", l.One)
	}
	return "load unread"
}

// diedOf is what the last command said it died of, for a failure message.
func diedOf() string {
	for _, e := range []*ui.Ending{ui.Died.Load(), ui.Ended.Load()} {
		if e != nil {
			return ": " + e.What() + " " + e.Next()
		}
	}
	return ""
}

// timedOut says a command's failure was a fake that did not answer in time, and at what
// load, or is empty when it was something else.
func timedOut() string {
	d := ui.Died.Load()
	if d == nil || !strings.Contains(d.What(), "did not answer in") {
		return ""
	}
	return ": " + d.What() + ", at " + loadNow()
}
