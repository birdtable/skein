package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// jobHome is a home of the test's own whose machine.toml is body, with the disk
// floor off: a skein job a test runs as its own program reads the real disk of
// the machine the tests run on, and waits where little of it is free.
func jobHome(t *testing.T, body string) {
	t.Helper()
	isolate.Folders(t)
	writeFile(t, machineFile(t), "disk.available = \"0\"\n"+body)
}

// machineFile is the machine.toml a command of this test reads, its folder
// made.
func machineFile(t *testing.T) string {
	t.Helper()
	p, err := machine.ConfigPath(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// twoJobs is a machine.toml that names two jobs.
const twoJobs = "[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test *)\"]\n\n[jobs.lint]\nslots = 1\ncommands = [\"Bash(npm run lint)\"]\n"

// startedApart is proc.StartDetached, but in the test's own Windows job where
// that lets no program leave it, as skein job's slot does not: what is read
// here is the run from a later call, and proc's own test holds the leaving.
func startedApart(program string, args []string, dir string, env []string, log string) (int, string, error) {
	pid, start, err := proc.StartDetached(program, args, dir, env, log)
	if !errors.Is(err, gp.ErrNoBreakaway) {
		return pid, start, err
	}
	out, err := os.OpenFile(log, os.O_TRUNC|os.O_WRONLY, 0o600) // the refused start made it
	if err != nil {
		return 0, "", err
	}
	defer out.Close() // the process holds its own copy
	tree, err := gp.Start(gp.Detached{Path: program, Args: args, Dir: dir, Env: env, Output: out})
	if err != nil {
		return 0, "", err
	}
	start, err = proc.Start(tree.Leader.Pid())
	return tree.Leader.Pid(), start, err
}

// A run started with --detach goes on once the call that started it has
// returned, and a later call reads its own exit and the last of its log. A
// skein job the command runs itself keeps no exit of the run's.
//
// What it costs when this fails: a gate longer than a tool call's 600 s has
// no verdict and is run again, or is read green while it still runs, from the
// exit of a job inside it.
func TestADetachedRunIsReadFromALaterCall(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's wiring
	skein := clitest.Binary(t) // before jobHome moves the folder Windows keeps go's build cache in
	jobHome(t, twoJobs)
	swap(t, &jobProgram, func() (string, error) { return skein, nil })
	swap(t, &StartJobRun, startedApart)
	swap(t, &JobRunAlive, spec.Liveness(proc.Alive))
	d := envDirs(t)
	goOn := filepath.Join(isolate.TempDir(t), "go-on")
	script := `"` + filepath.ToSlash(skein) + `" job lint -- sh -c "exit 0"; echo inner ended; while [ ! -f "` + filepath.ToSlash(goOn) + `" ]; do sleep 0.1; done; echo told; exit 3`
	out, code := capture(t, func() int {
		return Job(d, JobOptions{Name: "heavy-test", Detach: true, Argv: []string{"sh", "-c", script}})
	})
	id, _, _ := strings.Cut(out, "\n")
	if code != 0 || !strings.Contains(out, "skein job wait "+id) {
		t.Fatalf("the start: exit %d:\n%s", code, out)
	}
	log, err := jobs.DetachedLog(d, id)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); ; <-time.After(50 * time.Millisecond) {
		if b, _ := os.ReadFile(log); strings.Contains(string(b), "inner ended") {
			break
		} else if time.Now().After(end) {
			t.Fatalf("the run did not get past the job inside it:\n%s", b)
		}
	}
	if out, code := capture(t, func() int { return JobWait(t.Context(), d, JobWaitOptions{ID: id, Timeout: time.Second}) }); code != ending.Code(ending.Busy) || !strings.Contains(out, "still runs") {
		t.Errorf("while it runs: exit %d:\n%s", code, out)
	}
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := capture(t, func() int { return JobWait(t.Context(), d, JobWaitOptions{ID: id, Timeout: time.Minute}) }); code != 3 || !strings.Contains(out, "ended with exit 3") || !strings.Contains(out, "\ntold") {
		t.Errorf("once it ended: exit %d:\n%s", code, out)
	}
	out, code = capture(t, func() int { return JobWait(t.Context(), d, JobWaitOptions{ID: id, JSON: true}) })
	var v jobs.Verdict
	if err := json.Unmarshal([]byte(out), &v); err != nil || code != 3 || v.State != jobs.DetachedEnded || v.Exit == nil || *v.Exit != 3 {
		t.Errorf("as JSON: exit %d, %v:\n%s", code, err, out)
	}
}

// What is refused before a slot is asked for is refused by --detach itself,
// with nothing started; a wait on no run is bad usage, and one on a run whose
// process is gone says there is no verdict and fails.
//
// What it costs when this fails: an agent gets an id for a run that never
// was, and learns of its typing error from a wait minutes later.
func TestDetachRefusesWhatARunWould(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's wiring
	jobHome(t, twoJobs)
	swap(t, &StartJobRun, func(string, []string, string, []string, string) (int, string, error) {
		t.Error("a run was started")
		return 0, "", nil
	})
	swap(t, &JobRunAlive, func(int, string) spec.Tri { return spec.No })
	d := envDirs(t)
	for _, c := range []struct {
		o    JobOptions
		want string
	}{
		{JobOptions{Name: "nope", Argv: []string{"true"}}, ending.Usage},
		{JobOptions{Name: "heavy-test"}, ending.Usage},
		{JobOptions{Name: "lint", Argv: []string{"npm", "test", "x"}}, ending.Refused},
	} {
		c.o.Detach = true
		if out, code := capture(t, func() int { return Job(d, c.o) }); code != ending.Code(c.want) {
			t.Errorf("%s %q: exit %d, want %s:\n%s", c.o.Name, c.o.Argv, code, c.want, out)
		}
	}
	if _, code := capture(t, func() int { return JobWait(t.Context(), d, JobWaitOptions{ID: "20200101T000000Z-00000000"}) }); code != ending.Code(ending.Usage) {
		t.Errorf("no such run: exit %d", code)
	}
	id, err := jobs.NewDetached(d, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.KeepDetached(d, jobs.Detached{ID: id, Job: "heavy-test", Command: "npm test", PID: 1 << 22, Started: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if out, code := capture(t, func() int { return JobWait(t.Context(), d, JobWaitOptions{ID: id}) }); code != ending.Code(ending.Failed) || !strings.Contains(out, "no verdict") {
		t.Errorf("a run that died: exit %d:\n%s", code, out)
	}
}

// A detached run's environment is its caller's without SKEIN_JOB: it outlives
// the run it was started in, and holds none of its slot.
//
// What it costs when this fails: a detached gate started from inside a held
// run is told it waits behind a wrapper it is not in.
func TestADetachedRunIsNotInsideItsCallersSlot(t *testing.T) {
	t.Parallel()
	got := detachedEnv([]string{"A=1", spec.EnvJob + "=check/0/7", spec.EnvJob + "S=2", "B=3"})
	if want := []string{"A=1", spec.EnvJob + "S=2", "B=3"}; !slices.Equal(got, want) {
		t.Errorf("the run's environment is %q, want %q", got, want)
	}
}

// The run --detach started lets a program of it leave its job, and a run in
// its caller's own session does not.
//
// What it costs when this fails: on Windows a session host started in a
// detached run is refused; or any run's programs may outlive its stop.
func TestOnlyADetachedRunLetsAProgramLeave(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's wiring
	jobHome(t, twoJobs)
	var lets []bool
	wired := new(spec.Launchers)
	if err := wired.SetJobHost(func(ctx context.Context, _ io.Writer, _ []string, _ ...func(string) error) (int, error) {
		lets = append(lets, spec.LetsLeave(ctx))
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
	swap(t, &spec.Wired, wired)
	d := envDirs(t)
	id, err := jobs.NewDetached(d, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []JobOptions{{Name: "lint", Argv: []string{"true"}}, {Name: "lint", Argv: []string{"true"}, RunID: id}} {
		if out, code := capture(t, func() int { return Job(d, o) }); code != 0 {
			t.Fatalf("%+v: exit %d:\n%s", o, code, out)
		}
	}
	if !slices.Equal(lets, []bool{false, true}) {
		t.Errorf("a run and a detached one let a program leave: %v, want false and true", lets)
	}
}
