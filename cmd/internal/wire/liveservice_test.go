package wire

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/service"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// theRun is what TestMain read of the run before testkit took it away.
var theRun runsOn //nolint:gochecknoglobals // set once by TestMain, before any test

// runsOn is where the tests run: hunt is whether that is the flake-hunt
// workflow on a computer GitHub hosts, and person the variables that lead the
// login service's tool to the account's own manager and its unit folder.
type runsOn struct {
	hunt   bool
	person map[string]string
}

// readRun is the run as getenv has it.
func readRun(getenv func(string) string) runsOn {
	r := runsOn{
		hunt:   getenv("RUNNER_ENVIRONMENT") == "github-hosted" && getenv("GITHUB_WORKFLOW") == "flake-hunt",
		person: map[string]string{appdirs.HomeVar: getenv(appdirs.HomeVar)},
	}
	if f, err := appdirs.Sources(appdirs.XDG); err == nil {
		for _, k := range []string{f.Config, f.Run} {
			if k != "" {
				r.person[k] = getenv(k)
			}
		}
	}
	return r
}

// ownUnit is the computer's own login service with the Engine's unit under a
// name of the test's, and env in what the unit runs with.
type ownUnit struct {
	service.Host
	label string
	env   map[string]string
}

func (o ownUnit) EngineLabel() string { return o.label }

func (o ownUnit) Enable(ctx context.Context, u spec.ServiceUnit) error {
	u.Env = maps.Clone(u.Env)
	maps.Copy(u.Env, o.env)
	return o.Host.Enable(ctx, u)
}

// realTool runs the service's own tool, as go-proc/service names it, with the
// account's variables: service.Exec refuses it under go test.
func realTool(ctx context.Context, argv []string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, service.ToolTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // G204: go-proc/service names the tool and its arguments
	c.Env = testkit.Clean(os.Environ())
	for k, v := range theRun.person {
		if v != "" {
			c.Env = append(c.Env, k+"="+v)
		}
	}
	out, err := c.CombinedOutput()
	if ended := (*exec.ExitError)(nil); errors.As(err, &ended) && ended.Exited() {
		return out, ended.ExitCode(), nil
	}
	return out, 0, err
}

// liveEngine is a real Engine under the computer's own login service.
type liveEngine struct {
	unit ownUnit
	d    paths.Dirs
	door spec.EngineDoor
}

// upWithin is how long an Engine a person starts or restarts has to answer:
// far under the unit's pause, spec.ServicePause, which neither may wait out.
// firstWithin is the login's own start, whose program the system has never
// run and may look over first.
const (
	upWithin    = 10 * time.Second
	firstWithin = 25 * time.Second
)

// limited is a context of t's that ends after d: the time a step is given.
func limited(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	t.Cleanup(cancel)
	return ctx
}

// up waits until the unit runs a process that is not before and its Engine
// answers, and is that process. An Engine that is not up as limit ends, which
// began with the step, fails t.
func (e liveEngine) up(limit context.Context, t *testing.T, step string, before int) int {
	t.Helper()
	began, last := time.Now(), "it was never looked at"
	for limit.Err() == nil {
		job, stateErr := e.unit.State(limit, e.unit.label)
		doorErr := e.door.Up(limit)
		if stateErr == nil && doorErr == nil && job.PID != 0 && job.PID != before {
			t.Logf("%s: the Engine is up as process %d, %s after the command ended", step, job.PID, time.Since(began).Round(time.Millisecond))
			return job.PID
		}
		if limit.Err() == nil { // a look the limit cut says nothing of the unit
			last = fmt.Sprintf("the unit was %+v (%v) and the Engine's socket said %v", job, stateErr, doorErr)
		}
		wait(t, 100*time.Millisecond)
	}
	t.Fatalf("%s: no new Engine in the time it has, and process %d ran before it: %s", step, before, last)
	return 0
}

// wait waits d.
func wait(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-t.Context().Done():
		t.Fatal("the test ended while it waited")
	case <-time.After(d):
	}
}

// ran fails t where a command did not end well.
func ran(t *testing.T, step string, code int) {
	t.Helper()
	if code != 0 {
		t.Fatalf("%s: exit %d, want 0", step, code)
	}
}

// remove drops the test's unit, which ends its Engine, and says what is left.
func (e liveEngine) remove(ctx context.Context) error {
	if err := e.unit.Remove(ctx, e.unit.label); err != nil {
		return err
	}
	job, err := e.unit.State(ctx, e.unit.label)
	if err != nil {
		return err
	}
	if job.Installed || job.Enabled || job.PID != 0 {
		return errors.New("the login service still holds " + e.unit.label)
	}
	file, err := e.unit.UnitFile(e.unit.label)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(file); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("the unit's file is still there: " + file)
	}
	return nil
}

// folders is skein's folders as the environment has them now.
func folders(t *testing.T) paths.Dirs {
	t.Helper()
	d, err := dirs.ReadHere(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// newLiveEngine is an Engine built from this tree and set up for host, the
// computer's own login service, under a label, folders and a state of the
// test's own. Only its unit's file is in a folder of the account's, the one
// the service reads. The unit is dropped as t ends, failed or not.
func newLiveEngine(t *testing.T, host service.Host) liveEngine {
	t.Helper()
	from, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(from.State, testkit.ShortDir(t)) // the Engine's socket is in one of the two, held to a socket path's length
	t.Setenv(from.Run, testkit.ShortDir(t))
	own := map[string]string{from.Config: os.Getenv(from.Config), appdirs.HomeVar: os.Getenv(appdirs.HomeVar)}
	d := folders(t)
	program := enginetest.Program.Install(t, isolate.TempDir(t), spec.EngineProgram)
	for _, k := range []string{appdirs.HomeVar, from.Config} { // go-proc/service finds the unit folder by these
		t.Setenv(k, theRun.person[k])
	}
	e := liveEngine{d: d, door: engineclient.At(d.State),
		unit: ownUnit{Host: host, label: host.Label("live-" + strings.ToLower(rand.Text()[:10])), env: own}}
	was, beside := cmd.Service, cmd.EngineBeside
	cmd.UseService(e.unit)
	cmd.EngineBeside = func(string) string { return program }
	t.Cleanup(func() {
		cmd.UseService(was)
		cmd.EngineBeside = beside
	})
	t.Cleanup(func() {
		if err := e.remove(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("the test's unit is not gone: %v", err)
		}
	})
	return e
}

// A real Engine, built from this tree, under the computer's own login service
// and through skein's own commands: enabled and run as a login runs it, it is
// up; restarted within 30 s of its start, and again after 30 s, each time
// another process answers within 10 s; stopped, it stays stopped past the
// unit's pause; started, it is up; and disabled, it does not start at login
// and goes on running, and once its unit is dropped nothing of it is left.
// The unit has a name of the test's own, and the Engine its own folders.
//
// It is the same on every system. Where skein drives no login service, which
// is what go-proc/service's manager says, engine enable is refused and there
// is no unit to run. It takes two minutes and a service of the account's, so
// it runs in the flake-hunt workflow alone, on a computer GitHub hosts: never
// a person's.
//
// What it costs when this fails: every other test of the unit has a stand-in
// for the login service. A restart leaves the Engine down for the rest of
// the unit's pause and every agent's tool calls refused, or an Engine a
// person stopped starts itself again, and each test is green.
func TestARealLoginServiceRunsRestartsAndStopsTheEngine(t *testing.T) { //nolint:paralleltest // serial: it sets the environment and swaps the commands' login service
	host := service.New()
	if host.Manager() == spec.ManagerNone {
		if code := cmd.EngineEnable(t.Context(), folders(t)); code != ending.Code(ending.Refused) {
			t.Errorf("skein drives no login service here, and engine enable ended %d, want %d", code, ending.Code(ending.Refused))
		}
		return
	}
	if !theRun.hunt {
		t.Skip("it runs a unit under the account's own login service, so it runs only in the flake-hunt workflow on a computer GitHub hosts") //nolint:forbidigo // tests.admission.5: never on a person's computer
	}
	host.Run = realTool
	if _, err := host.State(t.Context(), host.Label("live-none")); errors.Is(err, spec.ErrNoLoginService) {
		t.Skipf("no login service answers here: %v", err) //nolint:forbidigo // tests.admission.5: go-proc/service says none runs for this account
	} else if err != nil {
		t.Fatalf("whether a login service answers could not be read: %v", err)
	}
	e := newLiveEngine(t, host)
	ctx := t.Context()

	ran(t, "enable", cmd.EngineEnable(ctx, e.d))
	if job, err := e.unit.State(ctx, e.unit.label); err != nil || !job.Enabled || job.PID != 0 {
		t.Fatalf("enabled, the unit is %+v, %v: want it to start at login and not to run", job, err)
	}
	first, early := limited(t, firstWithin), limited(t, 30*time.Second)
	if err := e.unit.Start(ctx, e.unit.label); err != nil { // as the login does: launchd loads the unit then, and not at engine enable
		t.Fatalf("the login's start of the unit: %v", err)
	}
	pid := e.up(first, t, "the login's start", 0)

	if early.Err() != nil {
		t.Fatal("the first restart comes 30s after the start or later, so it would hold nothing")
	}
	limit, late := limited(t, upWithin), limited(t, 35*time.Second)
	ran(t, "a restart within 30s", cmd.EngineRestart(ctx, e.d))
	pid = e.up(limit, t, "a restart within 30s of the start", pid)

	<-late.Done()
	limit = limited(t, upWithin)
	ran(t, "a later restart", cmd.EngineRestart(ctx, e.d))
	pid = e.up(limit, t, "a restart after 30s", pid)

	ran(t, "stop", cmd.EngineStop(ctx, e.d, cmd.EngineStopOptions{}))
	looks := 0
	for paused := limited(t, spec.ServicePause+5*time.Second); paused.Err() == nil; looks++ {
		job, err := e.unit.State(ctx, e.unit.label)
		if up := e.door.Up(ctx); err != nil || job.PID != 0 || !errors.Is(up, spec.ErrEngineDown) {
			t.Fatalf("look %d, a second apart, after the stop: the unit is %+v (%v) and the Engine's socket says %v: want it to stay stopped", looks, job, err, up)
		}
		wait(t, time.Second)
	}
	t.Logf("stopped, it was down in each of %d looks", looks)

	limit = limited(t, upWithin)
	ran(t, "start", cmd.EngineStart(ctx, e.d))
	pid = e.up(limit, t, "a start after a stop", pid)

	ran(t, "disable", cmd.EngineDisable(ctx, e.d))
	if job, err := e.unit.State(ctx, e.unit.label); err != nil || job.Enabled || job.PID != pid {
		t.Errorf("disabled, the unit is %+v, %v: want it not to start at login, and process %d to go on", job, err, pid)
	}
	if err := e.remove(ctx); err != nil {
		t.Errorf("the unit was dropped, and something of it is left: %v", err)
	}
	if err := e.door.Up(ctx); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("the unit was dropped, and the Engine's socket says %v: want it down", err)
	}
}

// The live test runs in the flake-hunt workflow on a computer GitHub hosts and
// nowhere else, so no person's run of the tests reaches it.
//
// What it costs when this fails: a person's own task accept or release puts a
// unit in their login service, or the hunt skips the test it was started for.
func TestTheLiveServiceTestRunsInTheHuntAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		where string
		env   []string
		want  bool
	}{
		{"a person's computer", nil, false},
		{"the hunt", []string{"github-hosted", "flake-hunt"}, true},
		{"a drain's proof", []string{"github-hosted", "test"}, false},
		{"the hunt on a computer of a person's", []string{"self-hosted", "flake-hunt"}, false},
	} {
		names := []string{"RUNNER_ENVIRONMENT", "GITHUB_WORKFLOW"}
		got := readRun(func(k string) string {
			if i := slices.Index(names, k); i >= 0 && i < len(c.env) {
				return c.env[i]
			}
			return ""
		}).hunt
		if got != c.want {
			t.Errorf("%s: the live test runs: %t, want %t", c.where, got, c.want)
		}
	}
}
