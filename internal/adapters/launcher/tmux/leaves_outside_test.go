package tmux

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-proc/service"
	"github.com/birdtable/go-testkit"
)

// A GitHub-hosted runner holds its steps in a job that lets nothing leave, so
// a test of leaving can't run in what they start. There the system's own
// scheduler starts this test binary, and that binary runs the test again.
const (
	// outsideArg makes this test binary, started by the scheduler, runOutside.
	outsideArg = "tmux-test-outside"
	// outsideEnv marks the test binary runOutside starts.
	outsideEnv = "TMUX_TEST_OUTSIDE"
	// hostedVar is what GitHub sets on each runner, and hosted all of it on one
	// it hosts. A runner of a person's own computer says otherwise.
	hostedVar = "RUNNER_ENVIRONMENT"
	hosted    = hostedVar + "=github-hosted"
	// outsideLife is how long the test may take there, its start included.
	outsideLife = 2 * time.Minute
)

// onHosted is whether env is one of a runner GitHub hosts.
func onHosted(env []string) bool { return slices.Contains(env, hosted) }

// asked is what runOutside is given over its connection.
type asked struct {
	Test, Dir string
	Env       []string
}

// scheduler runs the scheduler's own tool in env, and refuses to anywhere but
// on a runner GitHub hosts: a task is the machine's, and is never made on a
// person's.
func scheduler(env []string) service.Runner {
	return func(ctx context.Context, argv []string) ([]byte, int, error) {
		if !onHosted(env) {
			return nil, 0, errors.New("a test asks the scheduler for a task on a runner GitHub hosts alone")
		}
		path, err := exec.LookPath(argv[0])
		if err != nil {
			return nil, 0, err
		}
		r, err := proc.Run(ctx, proc.Cmd{Path: path, Args: argv[1:], Env: env, Timeout: 30 * time.Second, MaxOutput: 1 << 20})
		return append(r.Stdout, r.Stderr...), r.Code, err
	}
}

// outsideTask is the task name, which runs this test binary as runOutside with
// the address to ask at.
func outsideTask(name, addr string) (service.Plan, error) {
	exe, err := os.Executable()
	if err != nil {
		return service.Plan{}, err
	}
	return service.Description{Name: name, Argv: []string{exe, outsideArg, name, addr}, OneShot: true}.Plan()
}

// outsideTheJob has the scheduler run t again out of this process's jobs, and
// fails t unless it ran there and passed. Anywhere but on a runner GitHub
// hosts it skips t and starts nothing.
func outsideTheJob(t *testing.T) {
	t.Helper()
	env := append(testkit.Clean(os.Environ()), hostedVar+"="+os.Getenv(hostedVar))
	if !onHosted(env) {
		t.Skip("these tests run in a Windows job that lets nothing leave, and only on a runner GitHub hosts are they started out of it") //nolint:forbidigo // tests.admission.5: a job that lets nothing leave refuses the start in a detached run too, so the run proves nothing
	}
	said := askOutside(t, env, func(name, addr string) {
		task, err := outsideTask(name, addr)
		if err != nil {
			t.Fatal(err)
		}
		run := scheduler(env)
		t.Cleanup(func() {
			if err := service.Remove(context.WithoutCancel(t.Context()), task, run); err != nil {
				t.Errorf("the task %s was not removed: %v", name, err)
			}
		})
		if err := service.Install(t.Context(), task, run); err != nil {
			t.Fatal(err)
		}
		if err := service.Start(t.Context(), task, run); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("out of the runner's job:\n| %s", strings.ReplaceAll(strings.TrimSpace(said), "\n", "\n| "))
	if !strings.Contains(said, "--- PASS: "+t.Name()+" ") || !strings.HasSuffix(said, "\nexit 0\n") {
		t.Error("the test did not pass out of the runner's job")
	}
}

// askOutside has start start runOutside, given a name of its own and the
// address to ask at, has it run t's test in env, and gives what it wrote.
func askOutside(t *testing.T, env []string, start func(name, addr string)) string {
	t.Helper()
	id := make([]byte, 6)
	if _, err := rand.Read(id); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	until := time.Now().Add(outsideLife)
	if err := l.SetDeadline(until); err != nil {
		t.Fatal(err)
	}
	start("skein-test-"+hex.EncodeToString(id), l.Addr().String())
	conn, err := l.Accept()
	if err != nil {
		t.Fatalf("the program started out of the runner's job never asked what to run: %v", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(until); err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(conn).Encode(asked{Test: t.Name(), Dir: dir, Env: append(slices.Clone(env), outsideEnv+"=1")}); err != nil {
		t.Fatal(err)
	}
	said, err := io.ReadAll(conn)
	if err != nil {
		t.Errorf("reading what the test wrote out of the runner's job: %v", err)
	}
	return string(said)
}

// runOutside is the program the task name runs: it asks at addr what to run,
// runs it, removes its own task, and writes there what the test wrote and its
// exit status. Where the test that asked is gone, however it ended, it ends
// the run and removes the task all the same.
func runOutside(name, addr string) int {
	ctx, end := context.WithTimeout(context.Background(), outsideLife)
	defer end()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return 1
	}
	defer conn.Close()
	var a asked
	if err := json.NewDecoder(conn).Decode(&a); err != nil {
		return 1
	}
	go func() {
		_, _ = io.Copy(io.Discard, conn) // nothing more is sent: this ends as the asker's end closes
		end()
	}()
	exe, err := os.Executable()
	if err != nil {
		return 1
	}
	var said bytes.Buffer
	run := exec.CommandContext(ctx, exe, "-test.run=^"+a.Test+"$", "-test.v", "-test.timeout="+outsideLife.String()) //nolint:gosec // this test binary itself
	run.Dir, run.Env, run.Stdout, run.Stderr, run.WaitDelay = a.Dir, a.Env, &said, &said, 5*time.Second
	ran := run.Run()
	task, err := outsideTask(name, addr)
	if err == nil {
		err = service.Remove(context.WithoutCancel(ctx), task, scheduler(a.Env))
	}
	if _, err := fmt.Fprintf(conn, "%srun: %v; its task removed: %v\nexit %d\n", said.String(), ran, err, run.ProcessState.ExitCode()); err != nil {
		return 1
	}
	return 0
}

// The scheduler's tool runs on a runner GitHub hosts and nowhere else: not
// where nothing says what machine it is, and not on a person's own runner.
//
// What it costs when this fails: a test leaves a task on a person's machine,
// beside the fleet that runs there.
func TestATaskIsAskedForOnAHostedRunnerAlone(t *testing.T) {
	t.Parallel()
	for _, env := range [][]string{nil, {"GITHUB_ACTIONS=true"}, {hostedVar + "="}, {hostedVar + "=self-hosted"}} {
		// a program that is nowhere: a guard that let it by would say so, and run nothing
		if _, _, err := scheduler(env)(t.Context(), []string{"no-such-tool"}); err == nil || errors.Is(err, exec.ErrNotFound) {
			t.Errorf("with %q: %v, want it refused before the tool is looked for", env, err)
		}
	}
	if _, _, err := scheduler([]string{hosted})(t.Context(), []string{"no-such-tool"}); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("on a hosted runner: %v, want the tool looked for", err)
	}
}
