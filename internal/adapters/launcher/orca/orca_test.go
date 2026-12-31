package orca

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-shell/shell"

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
	parent int    // the pid each is under; 0 is this process
	unread bool   // Alive reads nothing
	shell  string // the name of each terminal's process; "" is a plain shell
	child  string // the name of a program each shell runs; "" is none
	mid    bool   // a process of Orca's stands between the host and each shell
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
		i, err := os.Stat(f)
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
		if h.mid {
			t[pid+2<<24] = spec.Proc{PID: pid + 2<<24, PPID: parent, Start: at, Name: "orca-terminal-host"}
			parent = pid + 2<<24
		}
		t[pid] = spec.Proc{PID: pid, PPID: parent, Start: at, Name: cmp.Or(h.shell, gp.LocalFileName("sh")), Born: i.ModTime()}
		if h.child != "" {
			t[pid+1<<24] = spec.Proc{PID: pid + 1<<24, PPID: pid, Start: at, Name: h.child}
		}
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
			Restart: func(ctx context.Context) error { return restartOrca(ctx, l) },
			Tabs:    func() (int, error) { return len(tabsIn(t, dir)), nil },
			// a terminal skein has no record of is a person's shell as often
			// as a session, and Orca does not say which
			LeavesOutside: true,
		}
	})
}

// Where Orca can render no screen it answers with scrollback, and that is
// unread, never the screen.
//
// What it costs when this fails: a relink takes an old dialog in the
// scrollback for the one on the screen, and presses Enter on something else.
func TestScrollbackIsNeverReadAsTheScreen(t *testing.T) {
	dir := fakeOrca(t)
	l := launcher(t, dir)
	h, err := l.Start(t.Context(), "acme", "builder-2", command())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_FAKE_ORCA_SOURCE", "screen-unavailable")
	if got, err := l.Screen(t.Context(), h); err == nil || got != "" {
		t.Errorf("Screen with no screen rendered: %q, %v; want an error", got, err)
	}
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
	if hs, err := l.List(t.Context(), "acme"); !errors.Is(err, spec.ErrOrcaDown) {
		t.Errorf("List: %+v, %v; want Orca down", hs, err)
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
		}, "it may still be open, terminal term_", 1},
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

// On Linux, Orca holds each shell through a process of its own, so the shell
// is the terminal host's grandchild, and the start is kept.
//
// What it costs when this fails: no agent starts under Orca on Linux.
func TestAShellTwoDownFromTheHostIsKept(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	dir := fakeOrca(t)
	l := launcher(t, dir)
	l.Procs = func() (spec.Processes, error) { return held{dir: dir, mid: true}, nil }
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Errorf("Start: %v", err)
	}
}

// A start that may have left its program running is remembered: a kill
// before the terminal was recorded, a close that failed and an answer that
// was lost each refuse the next start, naming the file, while the project's
// other terminals still list, and what may run is handed back by its handle. One that
// surely runs nothing leaves no mark.
//
// What it costs when this fails: skein starts a second copy of an agent
// beside one it has no record of.
func TestAStartThatMayRunIsRemembered(t *testing.T) {
	type how struct {
		name    string
		prepare func(t *testing.T, dir string, l *Launcher) context.Context
		marked  bool
	}
	for _, c := range []how{
		{"killed once Orca made the terminal", func(t *testing.T, _ string, l *Launcher) context.Context {
			t.Helper()
			ctx, kill := context.WithCancel(t.Context())
			t.Cleanup(kill)
			l.Run = func(ctx context.Context, argv []string) ([]byte, error) {
				out, err := Exec(context.WithoutCancel(ctx), argv)
				if argv[2] == "create" {
					panic("killed")
				}
				return out, err
			}
			return ctx
		}, true},
		{"a close that failed", func(t *testing.T, dir string, l *Launcher) context.Context {
			t.Helper()
			t.Setenv("SKEIN_FAKE_ORCA_FAIL", "terminal close")
			l.Procs = func() (spec.Processes, error) { return held{dir: dir, parent: 1}, nil }
			return t.Context()
		}, true},
		{"an answer that was lost", func(t *testing.T, _ string, _ *Launcher) context.Context {
			t.Helper()
			t.Setenv("SKEIN_FAKE_ORCA_MUTE", "1")
			return t.Context()
		}, true},
		{"closed, and its process runs on", func(t *testing.T, dir string, l *Launcher) context.Context {
			t.Helper()
			l.closing = 200 * time.Millisecond
			l.Procs = func() (spec.Processes, error) { return stays{held{dir: dir, parent: 1}}, nil }
			return t.Context()
		}, true},
		{"closed", func(t *testing.T, dir string, l *Launcher) context.Context {
			t.Helper()
			l.Procs = func() (spec.Processes, error) { return held{dir: dir, parent: 1}, nil }
			return t.Context()
		}, false},
		{"a folder Orca does not know", func(t *testing.T, dir string, _ *Launcher) context.Context {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, "folders"), []byte("/w/other\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return t.Context()
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := fakeOrca(t)
			l := launcher(t, dir)
			run, procs := l.Run, l.Procs
			other, err := l.Start(t.Context(), "acme", "hub", command())
			if err != nil {
				t.Fatal(err)
			}
			ctx := c.prepare(t, dir, l)
			func() {
				defer func() { _ = recover() }()
				h, err := l.Start(ctx, "acme", "builder-2", command())
				if err == nil {
					t.Error("the start failed with no error")
				}
				if (h.Key != "") != c.marked {
					t.Errorf("it handed back %+v, want a key only where the program may run: %v", h, c.marked)
				}
			}()
			for _, k := range []string{"SKEIN_FAKE_ORCA_FAIL", "SKEIN_FAKE_ORCA_MUTE"} {
				t.Setenv(k, "")
			}
			if err := os.RemoveAll(filepath.Join(dir, "folders")); err != nil {
				t.Fatal(err)
			}
			l.Run, l.Procs = run, procs
			if hs, err := l.List(t.Context(), "acme"); err != nil || len(hs) != 1 || hs[0].Key != other.Key {
				t.Errorf("List: %+v, %v; want %s alone", hs, err, other.Key)
			}
			if _, err := l.Outside(t.Context(), "acme"); err != nil {
				t.Errorf("Outside: %v", err)
			}
			made := calls(t, dir, "terminal create")
			_, err = l.Start(t.Context(), "acme", "builder-2", command())
			file := filepath.Join(l.Records, "acme", "orca", "builder-2.json")
			switch {
			case c.marked && (err == nil || !strings.Contains(err.Error(), file) || calls(t, dir, "terminal create") != made):
				t.Errorf("the next start: %v, want it refused, naming %s, and no terminal made", err, file)
			case !c.marked && err != nil:
				t.Errorf("the next start: %v, want none", err)
			}
		})
	}
}

// stays is a process table whose processes outlive their terminal.
type stays struct{ held }

func (stays) Alive(int, string) spec.Tri { return spec.Yes }

// Open's line asks this machine's own Orca, as every other call does.
func TestOpenNamesThisMachinesOrca(t *testing.T) {
	t.Parallel()
	c, ok := (&Launcher{}).Open(spec.Handle{Launcher: program, Key: "term_1"})
	if want := "orca terminal focus --terminal term_1 --environment local"; !ok || strings.Join(c.Argv, " ") != want {
		t.Errorf("Open: %v, %v; want %s", c.Argv, ok, want)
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

// The line a refusal gives names the main clone, of a worktree and of the
// clone itself, ready to paste.
//
// What it costs when this fails: a person has to work out which folder Orca
// means, and pastes the agent's worktree.
func TestTheRepoAddLineNamesTheMainClone(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	clone, tree := filepath.Join(root, "acme"), filepath.Join(root, "builder-2")
	link := "gitdir: " + filepath.ToSlash(filepath.Join(clone, ".git", "worktrees", "builder-2")) + "\n"
	if err := errors.Join(os.MkdirAll(filepath.Join(clone, ".git"), 0o700), os.MkdirAll(tree, 0o700),
		os.WriteFile(filepath.Join(tree, ".git"), []byte(link), 0o600)); err != nil {
		t.Fatal(err)
	}
	l := &Launcher{Shell: shell.POSIX}
	want, err := shell.Quote(shell.POSIX, []string{"orca", "repo", "add", "--path", clone})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{tree, clone} {
		if got := l.repoAdd(dir); got != want {
			t.Errorf("of %s the line is %q, want %q", dir, got, want)
		}
	}
	if got := l.repoAdd(root); !strings.Contains(got, "<the repo's main clone>") {
		t.Errorf("of a folder in no repo the line is %q", got)
	}
}
