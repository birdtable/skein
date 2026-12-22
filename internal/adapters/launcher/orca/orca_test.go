package orca

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/launcher/launchertest"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// held is the process table of the stand-in's terminals: each pid it wrote,
// as a child of the terminal host the stand-in names, this process.
type held struct {
	dir    string
	parent int  // the pid each is under; 0 is this process
	unread bool // Alive reads nothing
	spec.Processes
}

func (h held) ReadTable() (spec.ProcTable, error) {
	files, err := filepath.Glob(filepath.Join(h.dir, "term", "*", "pid"))
	if err != nil {
		return nil, err
	}
	t := spec.ProcTable{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			return nil, err
		}
		at, err := proc.StartOf(pid)
		if err != nil {
			return nil, err
		}
		parent := h.parent
		if parent == 0 {
			parent = os.Getpid()
		}
		t[pid] = spec.Proc{PID: pid, PPID: parent, Start: at}
	}
	return t, nil
}

func (h held) Alive(pid int, start string) spec.Tri {
	if h.unread {
		return spec.Unread
	}
	if at, err := proc.StartOf(pid); err != nil || at != start {
		return spec.No
	}
	return spec.Yes
}

// fakeOrca places the stand-in and is its folder.
func fakeOrca(t *testing.T) string {
	t.Helper()
	dir := isolate.TempDir(t)
	t.Setenv("SKEIN_ORCA", standin.Place(t, isolate.TempDir(t), "orca"))
	t.Setenv("SKEIN_FAKE_ORCA_DIR", dir)
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(dir, "term")) })
	return dir
}

func launcher(t *testing.T, dir string) *Launcher {
	t.Helper()
	return &Launcher{Run: Exec, Records: isolate.TempDir(t), Procs: func() (spec.Processes, error) { return held{dir: dir}, nil }}
}

func command() spec.Command {
	return spec.Command{Argv: []string{"claude", "--name", "builder-2", "--", "Pick up your next ticket."}, Dir: work, Env: map[string]string{"SKEIN_AGENT": "builder-2"}}
}

const work = "/w/acme"

// plant makes a terminal as a person does, by hand, with title in work, and
// is its handle.
func plant(ctx context.Context, t *testing.T, title string) string {
	t.Helper()
	var r struct{ Terminal terminal }
	l := &Launcher{Run: Exec}
	if err := l.ask(ctx, &r, "terminal", "create", "--worktree", "path:"+work, "--title", title); err != nil {
		t.Fatal(err)
	}
	return r.Terminal.Handle
}

func calls(t *testing.T, dir, what string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), what)
}

func settled() spec.Settled {
	zero := 0
	return spec.Settled{Agent: "builder-2", Dirty: &zero, Unpushed: &zero, StoodDown: true}
}

// Orca runs the Launcher's contract suite, through the stand-in
// SKEIN_ORCA names; the terminal skein did not start has an agent's own
// title and folder.
//
// What it costs when this fails: a stop closes a person's terminal, or
// leaves an agent's running with nothing to close it (R2, R3).
func TestContract(t *testing.T) { //nolint:paralleltest // serial: each case sets SKEIN_ORCA and its fake's folder in the environment
	contract.Launcher(t, func(t *testing.T) contract.LauncherCase {
		t.Helper()
		dir := fakeOrca(t)
		l := launcher(t, dir)
		var reached atomic.Int64
		l.Run = func(ctx context.Context, argv []string) ([]byte, error) {
			reached.Add(1)
			return Exec(ctx, argv)
		}
		return contract.LauncherCase{
			Launcher: l, Project: "acme", Agent: "builder-2", Runs: true, Command: command(),
			Reached: func() int { return int(reached.Load()) },
			PlantOutside: func() spec.Handle {
				return spec.Handle{Launcher: l.Name(), Agent: "builder-2", Key: plant(t.Context(), t, spec.SessionName("acme", "builder-2")), Version: spec.HandleVersion}
			},
		}
	})
	launchertest.Run(t, func(t *testing.T) launchertest.Case {
		t.Helper()
		dir := fakeOrca(t)
		l := launcher(t, dir)
		return launchertest.Case{
			Launcher: l, Command: command(),
			PID: func(_ context.Context, h spec.Handle) (int, error) {
				s, err := l.ours(h)
				return s.PID, err
			},
			Runs: func(_ context.Context, h spec.Handle) (int, error) {
				b, err := os.ReadFile(filepath.Join(dir, "term", h.Key, "pid"))
				if err != nil {
					return 0, err
				}
				return strconv.Atoi(strings.TrimSpace(string(b)))
			},
			Outside: func(ctx context.Context, name string) error {
				plant(ctx, t, name)
				return nil
			},
			Skip: map[string]string{"listall": "a terminal skein has no record of is a person's shell as often as a session, and Orca does not say which, so ListAll leaves it out and Outside names it"},
		}
	})
}

// A person's terminal with an agent's title and folder is listed as theirs,
// and neither a handle of the agent's own marks under that terminal's name
// nor one of the terminal's true marks, which no record of skein's holds,
// types into it or closes it.
//
// What it costs when this fails: skein types an agent's note into a
// person's shell, or ends their work.
func TestAPersonsLookalikeIsLeftAlone(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	dir := fakeOrca(t)
	l := launcher(t, dir)
	h, err := l.Start(t.Context(), "acme", "builder-2", command())
	if err != nil {
		t.Fatal(err)
	}
	theirs := plant(t.Context(), t, spec.SessionName("acme", "builder-2"))
	if hs, err := l.List(t.Context(), "acme"); err != nil || len(hs) != 1 || hs[0].Key != h.Key {
		t.Errorf("List: %+v, %v; want %s alone", hs, err, h.Key)
	}
	outs, err := l.Outside(t.Context(), "acme")
	if err != nil || len(outs) != 1 || outs[0].Key != theirs {
		t.Errorf("Outside: %+v, %v; want %s alone", outs, err, theirs)
	}
	s, err := l.ours(h)
	if err != nil {
		t.Fatal(err)
	}
	s.Handle = theirs
	term, err := l.show(t.Context(), theirs)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "term", theirs, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	start, err := proc.StartOf(pid)
	if err != nil {
		t.Fatal(err)
	}
	truly := s
	truly.Incarnation, truly.PID, truly.Started = term.Incarnation, pid, start
	for name, state := range map[string]handleState{"the agent's marks": s, "the terminal's own marks": truly} {
		forged := spec.NewHandle(l.Name(), "builder-2", theirs, state)
		if err := l.Send(t.Context(), forged, "hello"); err == nil {
			t.Errorf("%s: a note was typed into a person's terminal", name)
		}
		if err := l.CloseSettled(t.Context(), forged, 0, settled()); err == nil {
			t.Errorf("%s: a close of a person's terminal was no error", name)
		}
	}
	if n := calls(t, dir, "terminal send --terminal "+theirs) + calls(t, dir, "terminal close --terminal "+theirs); n != 0 {
		t.Errorf("%d calls touched a person's terminal", n)
	}
	if err := l.CloseSettled(t.Context(), h, 0, settled()); err != nil {
		t.Errorf("the agent's own close: %v", err)
	}
}

// With Orca not running every read is unread, never none and never gone, and
// a start makes no terminal and leaves no file behind.
//
// What it costs when this fails: an agent that runs on while Orca is closed
// reads as gone, and skein starts a second copy of it.
func TestOrcaNotRunningIsUnread(t *testing.T) {
	dir := fakeOrca(t)
	l := launcher(t, dir)
	h, err := l.Start(t.Context(), "acme", "builder-2", command())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_FAKE_ORCA_DOWN", "1")
	if hold, _, err := l.State(t.Context(), h); err == nil || hold.Is != spec.HoldUnread || !strings.Contains(err.Error(), "Orca is not running") {
		t.Errorf("State: %+v, %v; want unread", hold, err)
	}
	if hs, err := l.List(t.Context(), "acme"); err == nil {
		t.Errorf("List: %+v and no error", hs)
	}
	if outs, err := l.Outside(t.Context(), "acme"); !errors.Is(err, spec.ErrOutsideUnread) || outs != nil {
		t.Errorf("Outside: %+v, %v", outs, err)
	}
	for _, agent := range []string{"builder-2", "builder-3"} {
		if _, err := l.Start(t.Context(), "acme", agent, command()); err == nil {
			t.Errorf("%s started with Orca down", agent)
		}
	}
	if n := calls(t, dir, "terminal create"); n != 1 {
		t.Errorf("terminal create ran %d times, want once", n)
	}
	left, err := filepath.Glob(filepath.Join(l.Records, "acme", "orca", "*-*-*"))
	if err != nil || len(left) != 0 {
		t.Errorf("start files left: %v, %v", left, err)
	}
}

// Each way a start is refused: what it says, and that it leaves no terminal
// it made open.
//
// What it costs when this fails: a second copy of an agent, or one nothing
// can stop.
func TestAStartIsRefused(t *testing.T) { //nolint:paralleltest // serial: each case sets the fake's folder in the environment
	for _, c := range []struct { //nolint:paralleltest // serial: each case sets the fake's folder in the environment
		name    string
		prepare func(t *testing.T, dir string, l *Launcher)
		want    string
		closed  int
	}{
		{"it runs already", func(t *testing.T, _ string, l *Launcher) {
			t.Helper()
			if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
				t.Fatal(err)
			}
		}, "already runs in Orca's terminal", 0},
		{"Orca lost the terminal and its process runs on", func(t *testing.T, dir string, l *Launcher) {
			t.Helper()
			h, err := l.Start(t.Context(), "acme", "builder-2", command())
			if err != nil {
				t.Fatal(err)
			}
			l.Procs = func() (spec.Processes, error) { return always{}, nil }
			if err := os.RemoveAll(filepath.Join(dir, "term", h.Key)); err != nil {
				t.Fatal(err)
			}
		}, "still runs", 0},
		{"a folder Orca does not know", func(t *testing.T, dir string, _ *Launcher) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, "folders"), []byte("/w/other\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "orca repo add --path", 0},
		{"a host that keeps nothing", func(t *testing.T, _ string, _ *Launcher) {
			t.Helper()
			t.Setenv("SKEIN_FAKE_ORCA_HOST", "unverifiable")
		}, "may not outlive Orca", 0},
		{"a terminal outside the host", func(_ *testing.T, dir string, l *Launcher) {
			l.Procs = func() (spec.Processes, error) { return held{dir: dir, parent: 1}, nil }
		}, "is not under Orca's terminal host", 1},
		{"a terminal outside the host that can't be closed", func(t *testing.T, dir string, l *Launcher) {
			t.Helper()
			t.Setenv("SKEIN_FAKE_ORCA_FAIL", "terminal close")
			l.Procs = func() (spec.Processes, error) { return held{dir: dir, parent: 1}, nil }
		}, "it is still open, terminal term_", 1},
		{"an answer that was lost", func(t *testing.T, _ string, _ *Launcher) {
			t.Helper()
			t.Setenv("SKEIN_FAKE_ORCA_MUTE", "1")
		}, "builder-2 may be running", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := fakeOrca(t)
			l := launcher(t, dir)
			c.prepare(t, dir, l)
			if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Start: %v, want %q", err, c.want)
			}
			if n := calls(t, dir, "terminal close"); n != c.closed {
				t.Errorf("terminal close ran %d times, want %d", n, c.closed)
			}
		})
	}
}

// always is a process table in which every pid still runs.
type always struct{ spec.Processes }

func (always) Alive(int, string) spec.Tri { return spec.Yes }

// A program that ended by itself is gone, with the status it exited with,
// and the agent starts again.
func TestAnEndedProgramIsGoneWithItsStatus(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	dir := fakeOrca(t)
	l := launcher(t, dir)
	h, err := l.Start(t.Context(), "acme", "builder-2", command())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "term", h.Key, "dead"), []byte("3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l.Procs = func() (spec.Processes, error) { return never{held{dir: dir}}, nil }
	hold, _, err := l.State(t.Context(), h)
	if err != nil || hold.Is != spec.HoldGone || hold.Exit == nil || *hold.Exit != 3 {
		t.Errorf("State: %+v, %v; want gone with 3", hold, err)
	}
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Errorf("the next start: %v", err)
	}
}

// never is a process table in which every pid has ended.
type never struct{ held }

func (never) Alive(int, string) spec.Tri { return spec.No }

// A start file, run by this system's own shell, gives its program the
// command's variables and none of the Engine's, Orca's or another account's;
// it is gone before the program runs; and the same line run again, as a tab
// Orca brings back would run it, runs nothing.
//
// What it costs when this fails: an agent takes itself for the Engine's
// worker, or Orca brings back a tab and an agent runs twice.
func TestAStartFileRunsOnceInItsOwnEnvironment(t *testing.T) {
	t.Parallel()
	t.Run("this system's shell", func(t *testing.T) { t.Parallel(); runsOnce(t, here()) })
	// and sh's on a Windows with Git Bash; elsewhere it is the one above
	if _, err := exec.LookPath("sh"); err == nil && here() != shell.POSIX {
		t.Run("sh", func(t *testing.T) { t.Parallel(); runsOnce(t, shell.POSIX) })
	}
}

func runsOnce(t *testing.T, d shell.Dialect) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(isolate.TempDir(t), "ran")
	l := &Launcher{Records: isolate.TempDir(t), Env: func(string) string { return "" }}
	c := spec.Command{Argv: []string{self, helperArg, out}, Dir: isolate.TempDir(t),
		Env: map[string]string{"SKEIN_AGENT": "builder 2 & 100% <it's>"}}
	text, err := l.script(d, c)
	if err != nil {
		t.Fatal(err)
	}
	f, err := l.write("acme", "builder-2", d, text)
	if err != nil {
		t.Fatal(err)
	}
	run := func() error {
		argv := []string{"sh", f.path}
		if d == shell.Cmd {
			argv = []string{"cmd.exe", "/d", "/c", f.path}
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		p := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // the test's own start file
		p.Env = append(testkit.Clean(os.Environ()), "SKEIN_ENGINE_FLEET=acme", "SKEIN_WATCH_UNIT=u", "ORCA_PANE_KEY=k", spec.ConfigDirVar+"=/other", spec.PluginDirsVar+"=/theirs")
		said, err := p.CombinedOutput()
		t.Logf("%s", said)
		return err
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("the start file ended with %v, want its program's 3", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	want := []string{"SKEIN_AGENT=builder 2 & 100% <it's>"}
	if !slices.Equal(got, want) {
		t.Errorf("the program saw %q, want %q", got, want)
	}
	if _, err := os.Stat(f.path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the start file is still there: %v", err)
	}
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil {
		t.Error("the same line ran again with no error")
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the program ran a second time: %v", err)
	}
}

// helperArg is the first argument of the program a start file runs in a test.
const helperArg = "start-file-helper"

// helperProgram is that program: it writes each marker it sees to the file
// args names, and exits 3. TestMain runs it before the isolation, which
// would take the markers away.
func helperProgram(args []string) int {
	var saw []string
	for _, kv := range os.Environ() {
		for _, p := range []string{spec.EnvPrefix, orcaPrefix, spec.ConfigDirVar, spec.PluginDirsVar} {
			if strings.HasPrefix(kv, p) {
				saw = append(saw, kv)
			}
		}
	}
	slices.Sort(saw)
	if err := os.WriteFile(args[0], []byte(strings.Join(saw, "\n")), 0o600); err != nil {
		return 1
	}
	return 3
}

// A session gets skein's own folders, not those of whoever started Orca:
// they come from the home and, on Windows, LOCALAPPDATA. A command's own
// value wins.
//
// What it costs when this fails: an agent's hooks look for the Engine in
// another state folder, and reach another fleet's or none.
func TestAStartFileCarriesSkeinsFolders(t *testing.T) {
	t.Parallel()
	l := &Launcher{Env: func(k string) string { return "/skein/" + k }}
	env, err := l.environment(spec.Command{Env: map[string]string{"PATH": "/own"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_STATE_HOME"} {
		if env[k] != "/skein/"+k {
			t.Errorf("%s is %q, want skein's own", k, env[k])
		}
	}
	if env["PATH"] != "/own" {
		t.Errorf("PATH is %q, want the command's", env["PATH"])
	}
}

// What a start file can't carry is refused, a secret by its name alone.
func TestAStartFileRefusesWhatItCannotCarry(t *testing.T) {
	t.Parallel()
	l := &Launcher{Env: func(string) string { return "" }}
	const cmdAlone = "a line longer than cmd reads"
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	for name, c := range map[string]spec.Command{
		"a secret":     {Argv: []string{"claude"}, Env: map[string]string{"TOKEN": secret}},
		"a line end":   {Argv: []string{"claude"}, Env: map[string]string{"A": "x\ny"}},
		"no program":   {},
		"a line in it": {Argv: []string{"claude", "one\ntwo"}},
		cmdAlone:       {Argv: []string{"claude"}, Env: map[string]string{"A": strings.Repeat("x", 9000)}},
		"no such name": {Argv: []string{"claude"}, Env: map[string]string{"A B": "x"}},
	} {
		for _, d := range []shell.Dialect{shell.Cmd, shell.POSIX} {
			text, err := l.script(d, c)
			switch {
			case name == cmdAlone && d != shell.Cmd:
				if err != nil {
					t.Errorf("%s: sh refused it: %v", name, err)
				}
			case err == nil:
				t.Errorf("%s: a start file was written:\n%s", name, text)
			case strings.Contains(err.Error(), secret):
				t.Errorf("%s: the refusal prints the secret", name)
			}
		}
	}
}
