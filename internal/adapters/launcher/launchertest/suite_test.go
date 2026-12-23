package launchertest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/launcher/launchertest"
	"github.com/birdtable/skein/internal/adapters/launcher/superset"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// TestMain confines every test here: the agent or lander this runs under is
// not the one under test.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// hosted is the fake launcher hosting a real process per session, as a
// launcher does: its handle names the pid in its State, and the test keeps
// the process it started apart from the launcher, as the process table
// would read it.
type hosted struct {
	*fake.Launcher
	mu    sync.Mutex
	procs map[string]*exec.Cmd
	// lie, when set, is the pid Start names in place of the process's own.
	lie int
	// refusesPark is a launcher that closes only with a stand-down's
	// proof: its bare Close refuses, as if every close were a stop.
	refusesPark bool
}

type pidState struct {
	PID int `json:"pid"`
}

func (l *hosted) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	h, err := l.Launcher.Start(ctx, project, agent, c)
	if err != nil {
		return h, err
	}
	p := exec.Command(c.Argv[0], c.Argv[1:]...) //nolint:gosec,noctx // the test's own stand-in, ended by its close or the test's cleanup
	p.Env = testkit.Clean(os.Environ())
	if err := p.Start(); err != nil {
		return spec.Handle{}, err
	}
	l.mu.Lock()
	l.procs[h.Key] = p
	l.mu.Unlock()
	pid := p.Process.Pid
	if l.lie != 0 {
		pid = l.lie
	}
	h.State, _ = json.Marshal(pidState{PID: pid}) // a struct of one int
	return h, nil
}

func (l *hosted) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	if err := s.Check(); err != nil {
		return err
	}
	return l.close(ctx, h, grace)
}

func (l *hosted) Close(ctx context.Context, h spec.Handle, grace time.Duration) error {
	if l.refusesPark {
		return spec.ErrNotSettled
	}
	return l.close(ctx, h, grace)
}

// close ends h's session in the fake and its process.
func (l *hosted) close(ctx context.Context, h spec.Handle, grace time.Duration) error {
	if err := l.Launcher.Close(ctx, h, grace); err != nil {
		return err
	}
	l.end(h.Key)
	return nil
}

// end ends the process of key's session and reaps it.
func (l *hosted) end(key string) {
	l.mu.Lock()
	p := l.procs[key]
	delete(l.procs, key)
	l.mu.Unlock()
	if p != nil {
		_ = p.Process.Kill() // gone already is gone
		_ = p.Wait()         // a killed process's wait says so
	}
}

// runs is the pid of the process key's session runs as, from what the test
// started, never from the launcher's handle.
func (l *hosted) runs(_ context.Context, h spec.Handle) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if p, ok := l.procs[h.Key]; ok {
		return p.Process.Pid, nil
	}
	return 0, fmt.Errorf("no process runs for %s", h.Key)
}

// statePID is the pid a handle's State names.
func statePID(_ context.Context, h spec.Handle) (int, error) {
	var s pidState
	if err := json.Unmarshal(h.State, &s); err != nil {
		return 0, err
	}
	return s.PID, nil
}

// fakeCase is the fake under the suite, naming lie as its pid where it is
// not 0.
func fakeCase(t *testing.T, lie int) launchertest.Case {
	t.Helper()
	return hostedCase(t, &hosted{Launcher: fake.New(), procs: map[string]*exec.Cmd{}, lie: lie})
}

// hostedCase is l under the suite.
func hostedCase(t *testing.T, l *hosted) launchertest.Case {
	t.Helper()
	t.Cleanup(func() {
		for k := range l.procs {
			l.end(k)
		}
	})
	return launchertest.Case{
		Launcher: l,
		// a restart ends every session's process, and the launcher held
		// them in memory
		Restart: func(context.Context) error {
			for k := range l.procs {
				l.end(k)
			}
			l.Launcher = fake.New()
			return nil
		},
		Tabs:    func() (int, error) { return len(l.procs), nil },
		Command: spec.Command{Argv: []string{"sleep", "300"}},
		PID:     statePID,
		Runs:    l.runs,
		Outside: func(_ context.Context, name string) error {
			l.AddOutside(launchertest.Project, name, name)
			return nil
		},
	}
}

// The fake keeps the Launcher's contract.
//
// What it costs when this fails: the tests above the launchers run against
// a launcher that breaks a promise the real ones keep.
func TestTheFakeKeepsTheContract(t *testing.T) {
	t.Parallel()
	launchertest.Run(t, func(t *testing.T) launchertest.Case {
		t.Helper()
		return fakeCase(t, 0)
	})
}

// A launcher whose handle names a pid that is not the process the
// session runs as fails the suite's start row, pid 1 among them.
//
// What it costs when this fails: a launcher that names pid 1, or another
// agent's, passes the contract, and skein reads and signals the wrong
// process for a session.
func TestTheSuiteFailsALauncherThatNamesAnotherPid(t *testing.T) {
	t.Parallel()
	for _, lie := range []int{1, os.Getpid()} {
		r := &recorder{TB: t}
		done := make(chan struct{})
		go func() {
			defer close(done)
			launchertest.Start(r, fakeCase(t, lie))
		}()
		<-done
		if !strings.Contains(strings.Join(r.failed, "\n"), fmt.Sprintf("names pid %d", lie)) {
			t.Errorf("a launcher naming pid %d passed the start row: %q", lie, r.failed)
		}
	}
}

// A launcher that closes a session only with a stand-down's proof
// fails the suite's close row at its park, while its stop passes.
//
// What it costs when this fails: a launcher that refuses skein agent pause
// passes the contract, and park stops working on it unseen.
func TestTheSuiteFailsALauncherThatRefusesAPark(t *testing.T) {
	t.Parallel()
	l := &hosted{Launcher: fake.New(), procs: map[string]*exec.Cmd{}, refusesPark: true}
	r := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		launchertest.Closes(r, hostedCase(t, l))
	}()
	<-done
	if len(r.failed) != 1 || !strings.Contains(r.failed[0], "a park, a close with no stand-down") {
		t.Errorf("a launcher refusing a park, the close row said: %q; want only the park refused", r.failed)
	}
}

// recorder is a testing.TB whose failures are kept, not reported: the
// suite's verdict on a launcher made to break the contract.
type recorder struct {
	testing.TB
	failed []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.failed = append(r.failed, fmt.Sprintf(format, args...))
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.Errorf(format, args...)
	runtime.Goexit()
}

func (r *recorder) Helper() {}

// tmux keeps the Launcher's contract, through the stand-in
// SKEIN_TMUX names (internal/tooling/standin).
// tmux names no pane pid, so its pid row is skipped, saying so.
//
// What it costs when this fails: skein starts, closes or lists tmux
// sessions in a way the contract and the other launchers do not.
func TestTmuxKeepsTheContract(t *testing.T) {
	launchertest.Run(t, func(t *testing.T) launchertest.Case {
		t.Helper()
		p := standin.Place(t, t.TempDir(), "tmux")
		dir := t.TempDir()
		t.Setenv("SKEIN_TMUX", p)
		t.Setenv("SKEIN_TMUX_TIMEOUT", "60s")
		t.Setenv("SKEIN_FAKE_TMUX_DIR", dir)
		t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
		return launchertest.Case{
			Launcher: &tmux.Launcher{Run: tmux.Exec},
			// a restart ends the server, and every session with it
			Restart: func(ctx context.Context) error {
				es, err := os.ReadDir(filepath.Join(dir, "sessions"))
				if err != nil {
					return err
				}
				for _, e := range es {
					if _, err := tmux.Exec(ctx, []string{"tmux", "kill-session", "-t", e.Name()}); err != nil {
						return err
					}
				}
				return nil
			},
			Tabs: func() (int, error) {
				es, err := os.ReadDir(filepath.Join(dir, "sessions"))
				return len(es), err
			},
			Command: spec.Command{Argv: []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110", "--", "Pick up your next ticket."}},
			Runs: func(_ context.Context, h spec.Handle) (int, error) {
				b, err := os.ReadFile(filepath.Join(dir, "sessions", h.Key, "pid"))
				if err != nil {
					return 0, err
				}
				return strconv.Atoi(strings.TrimSpace(string(b)))
			},
			Outside: func(ctx context.Context, name string) error {
				_, err := tmux.Exec(ctx, []string{"tmux", "new-session", "-d", "-s", name, "--", "sh"})
				return err
			},
			Skip: map[string]string{"listall": "tmux's ListAll lists only sessions with skein's labels, so an outside one is left out until tmux lists sessions without them"},
		}
	})
}

// restartedSuperset is a Superset launcher a restart can replace.
type restartedSuperset struct{ *superset.Launcher }

// Superset keeps the Launcher's contract, through the stand-in
// SKEIN_SUPERSET names. It names no pid, and a test makes no workspace
// outside skein through it, so those rows are skipped, saying so.
//
// What it costs when this fails: skein starts, closes or lists Superset
// workspaces in a way the contract and the other launchers do not.
func TestSupersetKeepsTheContract(t *testing.T) {
	launchertest.Run(t, func(t *testing.T) launchertest.Case {
		t.Helper()
		p := standin.Place(t, t.TempDir(), "superset")
		t.Setenv("SKEIN_SUPERSET", p)
		dir := t.TempDir()
		t.Setenv("SKEIN_FAKE_SUPERSET_DIR", dir)
		t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
		l := &restartedSuperset{&superset.Launcher{Run: superset.Exec, Records: t.TempDir()}}
		return launchertest.Case{
			Launcher: l,
			// a restart ends skein too, and what a launcher remembers with it
			Restart: func(ctx context.Context) error {
				l.Launcher = &superset.Launcher{Run: superset.Exec, Records: l.Records}
				_, err := superset.Exec(ctx, []string{"superset", "fake", "restart"})
				return err
			},
			Tabs: func() (int, error) {
				ps, err := filepath.Glob(filepath.Join(dir, "ws", "*", "panes", "*"))
				return len(ps), err
			},
			Command: spec.Command{Argv: []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110", "--", "Pick up your next ticket."}},
		}
	})
}
