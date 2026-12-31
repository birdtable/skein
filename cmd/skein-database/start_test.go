package main

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/proc"
	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/standin"
)

const hang = time.Minute // a wait past it is a hang, not a limit

// a home is an account's folders of a test's own, short enough for a socket.
type home struct {
	own  []string // the variables that name them
	exe  string   // the program, or this test binary where it is
	dirs paths.Dirs
}

func newHome(t *testing.T) home {
	t.Helper()
	h := home{own: gp.HomeEnv(testkit.ShortDir(t))}
	vars := map[string]string{}
	for _, v := range h.own {
		name, value, _ := strings.Cut(v, "=")
		vars[name] = value
		if filepath.IsAbs(value) { // Windows names its home in two parts too
			if err := os.MkdirAll(value, 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	d, err := dirs.ReadHere(func(name string) string { return vars[name] })
	if err != nil {
		t.Fatal(err)
	}
	h.dirs = d
	return h
}

// itself is this test binary's file.
func itself(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

// start runs the program in h with env and args, ended with t.
func (h home) start(t *testing.T, env []string, args ...string) (*exec.Cmd, *bufio.Reader, spec.EngineStarted) {
	t.Helper()
	exe := h.exe
	if exe == "" {
		exe = itself(t)
	}
	c := exec.Command(exe, append([]string{asItself}, args...)...) //nolint:gosec,noctx // this test binary, ended below
	c.Env = append(append(testkit.Clean(os.Environ()), h.own...), env...)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = c.Wait(); close(ended) }() // killed, or its code is not what is asked
	t.Cleanup(func() {
		_ = c.Process.Kill() // it may have ended
		<-ended
	})
	return c, bufio.NewReader(out), spec.EngineStarted{PID: c.Process.Pid, Ended: ended}
}

// stopped is the program in h, stopped for good at step of its start.
func (h home) stopped(t *testing.T, step string) (*exec.Cmd, spec.EngineStarted) {
	t.Helper()
	c, out, ran := h.start(t, []string{stopsAt + "=" + step})
	if line, err := out.ReadString('\n'); strings.TrimSpace(line) != step {
		t.Fatalf("it printed %q, %v, want it stopped at %q", line, err, step)
	}
	return c, ran
}

// starter starts the program in h.
func (h home) starter(t *testing.T) databaseclient.Starter {
	t.Helper()
	return databaseclient.Starter{
		State: h.dirs.State,
		Start: func() (spec.EngineStarted, error) { _, _, ran := h.start(t, nil); return ran, nil },
		End:   proc.EndDatabase,
	}
}

// up is a client of the program in h, and its health.
func up(t *testing.T, s databaseclient.Starter) (*databaseclient.Program, spec.DatabaseHealth) {
	t.Helper()
	c, err := s.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	h, err := c.Health(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return c, h
}

// Killed at any step of its start, it leaves nothing that stops the next
// asker: another is started and answers.
//
// What it costs when this fails: a machine that lost power, or a person who
// ended a start, has a lock, a socket or a record that no start gets past.
func TestKilledAtAnyStepOfItsStartTheNextAskerIsAnswered(t *testing.T) {
	t.Parallel()
	for _, step := range process.Steps() {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			h := newHome(t)
			c, ran := h.stopped(t, step)
			if err := c.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			<-ran.Ended
			if _, got := up(t, h.starter(t)); got.PID == ran.PID || got.PID == 0 {
				t.Errorf("process %d answers, want another than the killed %d", got.PID, ran.PID)
			}
		})
	}
}

// In an account where skein never ran, with no folder of skein's at all, no
// skein-database is held, a stop finds none, and the first asker has one
// started that answers.
//
// What it costs when this fails: on a new machine the first command that
// needs a database is told the lock can't be read, and nothing starts.
func TestWithNoSkeinFolderTheFirstAskerIsAnswered(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	if _, err := os.Lstat(h.dirs.State); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("skein's state folder %s is there before anything ran: %v", h.dirs.State, err)
	}
	if pid, held, err := databaseclient.Held(h.dirs.State); held || err != nil {
		t.Errorf("before any ran, held is %t, process %d, %v, want no holder", held, pid, err)
	}
	if pid, err := databaseclient.Stop(t.Context(), h.dirs.State, proc.StopDatabase); pid != 0 || err != nil {
		t.Errorf("a stop before any ran ended process %d, %v, want none", pid, err)
	}
	if _, got := up(t, h.starter(t)); got.PID == 0 {
		t.Error("the one that answers names no process")
	}
}

// Two that ask at once, with none running, are answered by one process.
//
// What it costs when this fails: a person's command and the Engine, starting
// together, open one user's databases twice, or one of them is refused.
func TestTwoThatAskAtOnceAreAnsweredByOne(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	s := h.starter(t)
	type answer struct {
		client *databaseclient.Program
		err    error
	}
	got := make(chan answer, 2)
	for range cap(got) {
		go func() { c, err := s.Up(t.Context()); got <- answer{c, err} }()
	}
	pids := map[int]bool{}
	for range cap(got) {
		a := <-got
		if a.err != nil {
			t.Fatal(a.err)
		}
		t.Cleanup(a.client.Close)
		health, err := a.client.Health(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		pids[health.PID] = true
	}
	if len(pids) != 1 {
		t.Errorf("processes %v answer, want one", pids)
	}
}

// One that hangs as it starts is ended, and another answers.
//
// What it costs when this fails: a hung process holds the lock, and no fleet
// on the machine has its database until a person finds and ends it.
func TestAHungOneIsEndedAndAnotherAnswers(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	_, ran := h.stopped(t, process.StepListening)
	s := h.starter(t)
	s.HungAfter = time.Second
	if _, got := up(t, s); got.PID == ran.PID {
		t.Errorf("the hung process %d answers", got.PID)
	}
	select {
	case <-ran.Ended:
	case <-time.After(hang):
		t.Error("the hung one still runs")
	}
}

// Started as skein starts it, detached and with a bare environment, it finds
// the account's folders, answers, and writes to its day log.
//
// What it costs when this fails: it holds other databases than the person's,
// or a start that fails leaves no word why.
func TestStartedDetachedItAnswersAndKeepsItsLog(t *testing.T) { //nolint:paralleltest // it sets this process's variables, which a detached start is given its folders from
	h := newHome(t)
	for _, v := range h.own {
		name, value, _ := strings.Cut(v, "=")
		t.Setenv(name, value)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(h.dirs.State, names.Engine)
	s := h.starter(t)
	s.Start = func() (spec.EngineStarted, error) {
		ran, err := proc.StartDatabase(exe, filepath.Join(logs, spec.DatabasePanicFile), []string{asItself})
		if errors.Is(err, gp.ErrNoBreakaway) { // a Windows job that lets none leave, as an agent's shell does
			_, _, ran = h.start(t, []string{spec.DatabaseDayLogEnv + "=1"})
			return ran, nil
		}
		if err == nil {
			it := standin.Note(ran.PID)
			t.Cleanup(func() {
				if _, err := it.End(5 * time.Second); err != nil {
					t.Error(err)
				}
				<-ran.Ended
			})
		}
		return ran, err
	}
	_, got := up(t, s)
	if !strings.HasPrefix(got.Build, "skein-database v") {
		t.Errorf("its health says its build is %q", got.Build)
	}
	b, err := os.ReadFile(filepath.Join(logs, spec.DatabaseLogFile))
	if err != nil || !strings.Contains(string(b), "skein-database: "+process.StepServing) {
		t.Errorf("its day log holds %q, %v, want its steps", b, err)
	}
}

// A second one ends with skein's busy code, and an argument it does not know
// with usage's.
//
// What it costs when this fails: whoever started it can't tell another that
// runs from a failure.
func TestItsCodeSaysHowItEnded(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	h.stopped(t, process.StepServing)
	for want, args := range map[int][]string{3: nil, 2: {"-no-such-flag"}} {
		c, _, ran := h.start(t, nil, args...)
		select {
		case <-ran.Ended:
		case <-time.After(hang):
			t.Fatalf("with %q it runs on", args)
		}
		if got := c.ProcessState.ExitCode(); got != want {
			t.Errorf("with %q its code is %d, want %d", args, got, want)
		}
	}
}

// What whoever starts it hands over is each database's share, and a share
// not handed over is the default, its memory grown with the file.
//
// What it costs when this fails: a machine's memory limit is not kept, or a
// large fleet's database can't hold its own rows.
func TestTheSharesAreItsFlags(t *testing.T) {
	t.Parallel()
	o, err := optionsOf([]string{"-fleet-threads", "2", "-fleet-memory", "300000000"})
	if err != nil {
		t.Fatal(err)
	}
	const size = 200 << 20
	if got := shareOf(o.fleet, spec.FleetShare(), size); got != (spec.DatabaseShare{Threads: 2, Memory: 300000000}) {
		t.Errorf("a fleet's share is %+v, want the flags'", got)
	}
	if got, want := shareOf(o.machine, spec.MachineShare(), size), spec.MachineShare().Fit(size); got != want {
		t.Errorf("the machine's share is %+v, want %+v", got, want)
	}
	for _, args := range [][]string{{"-fleet-memory", "-1"}, {"-log-keep", "0"}, {"more"}} {
		if _, err := optionsOf(args); err == nil {
			t.Errorf("%q was taken", args)
		}
	}
}

// What the machine file sets of the databases' shares reaches the program that
// opens them, as the arguments whoever starts it gives it; what the file leaves
// unset, or sets to what it may not be, is left to the default.
//
// What it costs when this fails: [store] in machine.toml is read, checked and
// kept by nobody, or a bad line of it keeps skein-database from starting.
func TestTheMachineFilesSharesAreItsArguments(t *testing.T) {
	t.Parallel()
	threads, tooMany := 3, roster.MaxDatabaseThreads+1
	for _, c := range []struct {
		name  string
		store roster.Store
		want  options
	}{
		{"all set", roster.Store{Threads: &threads, Memory: "300M", MachineMemory: "1G"},
			options{fleet: spec.DatabaseShare{Threads: 3, Memory: 300 << 20}, machine: spec.DatabaseShare{Threads: 3, Memory: 1 << 30}}},
		{"none set", roster.Store{}, options{}},
		{"none it may be", roster.Store{Threads: &tooMany, Memory: "1M", MachineMemory: "much"}, options{}},
	} {
		c.want.logKeep = roster.Engine{}.LogKeepOr()
		got, err := optionsOf(appengine.DatabaseArgs(roster.Machine{Store: c.store}))
		if err != nil || got != c.want {
			t.Errorf("%s: it is started with %+v (%v), want %+v", c.name, got, err, c.want)
		}
	}
}

// A question asked over the socket is answered from the database its path
// names, and a message that writes is refused and writes nothing.
//
// What it costs when this fails: whoever looks gets no rows, or anyone who
// reaches the socket changes them.
func TestTheSocketAnswersQuestionsAndWritesNothing(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	p, _ := up(t, h.starter(t))
	machine := databaseclient.New(p.To("machine"), "run")
	err := machine.PutProject(t.Context(), spec.ProjectEntry{Name: "acme"})
	if refused := (*spec.DatabaseRefusal)(nil); !errors.As(err, &refused) {
		t.Errorf("a write came to %v, want it refused", err)
	}
	if got, err := machine.Projects(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("the projects are %v, %v, want none", got, err)
	}
	if _, err := databaseclient.New(p.To("fleet-tidy"), "run").Jobs(t.Context()); err == nil || !strings.Contains(err.Error(), "no such database") {
		t.Errorf("a fleet with no database: %v", err)
	}
}

// A restore ordered out of an agent's session is refused by the running
// program, which is told the agent by the client.
//
// What it costs when this fails: the refusal holds only where the sender
// says it is an agent, and no sender does.
func TestARestoreOutOfAnAgentsSessionIsRefused(t *testing.T) { // it sets SKEIN_AGENT, so it runs alone
	h := newHome(t)
	p, _ := up(t, h.starter(t))
	t.Setenv("SKEIN_AGENT", "builder-2")
	a, err := p.To("machine")(t.Context(), spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: "Restore"})
	if err != nil || a.Refused == nil || !strings.Contains(a.Refused.Text, "builder-2") {
		t.Errorf("an agent's restore came to %+v, %v, want it refused, naming the agent", a.Refused, err)
	}
}

// skein's stop ends the one that serves, by its lock, and leaves the lock
// free, so the next asker has another.
//
// What it costs when this fails: skein engine stop says skein-database is
// stopped while it holds the databases, or no start gets past its lock.
func TestAStopEndsTheOneThatServes(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	s := h.starter(t)
	_, first := up(t, s)
	pid, err := databaseclient.Stop(t.Context(), h.dirs.State, proc.StopDatabase)
	if err != nil || pid != first.PID {
		t.Fatalf("the stop answered process %d, %v, want %d", pid, err, first.PID)
	}
	if pid, held, err := databaseclient.Held(h.dirs.State); held || err != nil {
		t.Errorf("after the stop process %d holds the lock, %t, %v", pid, held, err)
	}
	if _, next := up(t, s); next.PID == first.PID || next.PID == 0 {
		t.Errorf("after the stop process %d answers, want another than %d", next.PID, first.PID)
	}
}
