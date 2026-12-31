// Package enginetest runs a real skein-engine for a suite that drives the
// real skein: a tool call is refused with no Engine and the ledger is the
// Engine's, so a case that makes a call, stops an agent or reads what a
// command recorded needs one on its own state folder.
package enginetest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest/reaper"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// Program is skein-engine as it is built, once for the process.
var Program = testkit.Build("cmd/skein-engine") //nolint:gochecknoglobals // one build per process

// Database is skein-database as it is built, once for the process. It lies
// beside skein-engine wherever a case puts one, as a release lays them out.
var Database = testkit.Build("cmd/skein-database") //nolint:gochecknoglobals // one build per process

// Warm builds skein-engine and skein-database, as Beside does on first use,
// and is the Engine's path, empty when either build failed, which Beside then
// names. A TestMain calls it before m.Run starts the tests' time limit.
func Warm() string {
	var wg sync.WaitGroup
	var database string
	wg.Go(func() { database = Database.Path() })
	p := Program.Path()
	wg.Wait()
	if database == "" {
		return ""
	}
	return p
}

// beside links skein-engine and skein-database beside the skein at path, once for the process.
// A shard's child finds the link its sibling made.
var beside struct { //nolint:gochecknoglobals // one link per process, as the build is
	once sync.Once
	err  error
	reap func() error
}

// Reaped is a TestMain's code once m.Run returned it: what the run's tests
// left running is ended, and the reaper, and a failure to is a red run.
func Reaped(code int) int {
	if beside.reap == nil {
		return code
	}
	if err := beside.reap(); err != nil {
		fmt.Fprintln(os.Stderr, "what the tests left running:", err) //nolint:forbidigo // a TestMain's last word, after the last test
		return max(code, 1)
	}
	return code
}

// Beside puts skein-engine and skein-database beside the skein t's runs
// start, as a release lays them out, and is the Engine's path. A hard link in testkit's own folder, as
// clitest's skein is, so its restore removes it too.
func Beside(t *testing.T) string {
	t.Helper()
	to := engine.Beside(clitest.Binary(t))
	if err := link(to); err != nil {
		t.Fatalf("could not put skein-engine beside skein: %v", err)
	}
	return to
}

// WarmBeside is Beside for a TestMain, before any case: whether a command
// finds skein-engine then never turns on which case ran first.
func WarmBeside() error {
	skein, err := clitest.BinaryPath()
	if err != nil {
		return err
	}
	return link(engine.Beside(skein))
}

// link makes Beside's links, the Engine's at to, and starts the reaper, once for the
// process: no Engine is beside skein before something will end it where the
// test binary dies.
func link(to string) error {
	beside.once.Do(func() {
		if beside.reap, beside.err = reaper.Start(); beside.err != nil {
			return
		}
		for _, l := range []struct {
			path func() string
			said func() string
			at   string
		}{
			{Program.Path, func() string { return Program.Run().Stderr }, to},
			{Database.Path, func() string { return Database.Run().Stderr }, engine.DatabaseBeside(to)},
		} {
			p := l.path()
			if p == "" {
				beside.err = errors.New(l.said())
				return
			}
			if err := os.Link(p, l.at); err != nil && !errors.Is(err, fs.ErrExist) {
				beside.err = err
				return
			}
		}
	})
	return beside.err
}

// Start gives env a state folder short enough for a socket's path, starts
// the Engine on it as a person does, skein engine start in dir, and returns
// once it answers. The Engine is stopped (End) when t ends, or
// sooner by the stop returned. A system it can't start on, with no
// Unix socket or no cgo, skips the test. Call it before the case writes to
// its state folder: what env named before is not carried over.
func Start(t *testing.T, dir string, env map[string]string) (stop func()) {
	t.Helper()
	env[clitest.VarState] = testkit.ShortDir(t)
	env[clitest.VarRun] = testkit.ShortDir(t)
	if env[clitest.VarConfig] == "" {
		env[clitest.VarConfig] = testkit.ShortDir(t)
	}
	MachineOfItsOwn(t, env)
	return Again(t, dir, env)
}

// startedAs is what skein engine start says of the Engine it started.
var startedAs = regexp.MustCompile(`started skein-engine as process (\d+)`)

// Again is Start on env as Start left it, its state folder and
// its machine.toml kept, for a case that stopped the one Start gave it.
func Again(t *testing.T, dir string, env map[string]string) (stop func()) {
	t.Helper()
	Beside(t)
	at := maps.Clone(env)     // as it is now: a case changes env after
	delete(at, "SKEIN_AGENT") // only a person starts or stops the Engine
	r := clitest.RunIn(t, dir, at, "engine", "start")
	pid := 0
	if m := startedAs.FindStringSubmatch(r.Out()); m != nil {
		pid, _ = strconv.Atoi(m[1]) //nolint:errcheck // digits alone, as startedAs matched them
	}
	born, bornErr := gp.StartOf(pid)
	stop = sync.OnceFunc(func() {
		if now, err := gp.StartOf(pid); err == nil && now.Equal(born) { // the same process, not a later one with its pid
			stopEngine(t, at, pid, born)
		}
		EndDatabase(t, stateOf(at))
	})
	if pid != 0 && bornErr == nil {
		t.Cleanup(stop)
		running.Store(at[clitest.VarState], stop)
	}
	if r.Code != 0 {
		skipOrFail(t, r.Out()+Output(at))
	}
	if pid == 0 || bornErr != nil {
		t.Fatalf("skein engine start left no Engine of its own running (%v):\n%s", bornErr, r.Out())
	}
	return stop
}

// stopWithin is how long an Engine that does not stop as it is asked is
// given to end on its signal before it is killed.
const stopWithin = 30 * time.Second

// End stops the Engine that runs on env's state folder, whatever agents the
// case leaves running, and is nil where none runs. It gives the Engine the
// stop Command and waits for it to end by the call skein engine stop makes
// once no agent runs (app/engine's Stop). The command itself refuses while
// one runs or claude's list can't be read, and its --with-agents waits on a
// stand-down that a case's stand-in session never answers. A case that tests
// the command runs the command.
func End(t *testing.T, env map[string]string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), time.Minute) // t's own has ended by its cleanups
	defer cancel()
	c, state := client(env), stateOf(env)
	owned, err := c.Fleets(ctx)
	if errors.Is(err, spec.ErrEngineDown) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("the fleets the Engine keeps: %w", err)
	}
	a, err := engine.Stop(ctx, c, owned.Fleets, state, takenWithin, engine.Workers{
		Left:    engineclient.TracesAt(state).LastStop,
		Waiting: func([]string, time.Duration) {},
	})
	if err != nil {
		return err //nolint:wrapcheck // it says what the Engine did not do, as skein engine stop prints it
	}
	if a.Code != 0 {
		return fmt.Errorf("the Engine refused the stop, code %d: %+v", a.Code, a.Actions)
	}
	return nil
}

// takenWithin is how long the Engine is given to take a stop, and to end
// past what it gives its workers: what skein engine stop gives it.
const takenWithin = 10 * time.Second

// stopEngine stops the Engine at pid, started at born, with End, and fails t
// where it, or a process it started, is still running after: a worker that
// outlives its Engine is a leak, and an End that finds no Engine on env's
// state folder stopped nothing. What is left is ended.
func stopEngine(t *testing.T, env map[string]string, pid int, born gp.Born) {
	t.Helper()
	// The tree is read before the Engine ends: once it has, nothing names
	// the children it leaves.
	table, _ := gp.Table() //nolint:errcheck // a tree not read has nothing to check after
	noted := standin.NotedAs(pid, born)
	below := standin.Below(noted, table)
	err := End(t, env)
	if ended := endedWithin(pid, born, 5*time.Second); err != nil || !ended {
		t.Errorf("the stop of the Engine, process %d: ended %t, %v\nthe Engine said:\n%s", pid, ended, err, Output(env))
		_, _ = noted.End(stopWithin) //nolint:errcheck // the test has failed already, naming the stop
		return
	}
	// skein engine stop ends skein-database after the Engine, which started it
	// and leaves it to run; End alone does not.
	EndDatabase(t, stateOf(env))
	// A session the Engine started is left running: it is the host's, not the
	// Engine's. Its stand-in is under the Engine only while the call that
	// started it still runs.
	argv := map[int][]string{}
	all, _ := gp.Cmdlines() //nolint:errcheck // one not read is told by its pid, and counts
	for _, c := range all {
		argv[c.Pid] = c.Argv
	}
	var left []string
	for _, n := range below {
		if standin.SessionHold(argv[n.PID]) {
			continue
		}
		end, err := n.End(5 * time.Second)
		switch {
		case errors.Is(err, standin.ErrStartUnread):
			t.Errorf("skein-engine's %v", err)
		case err == nil && len(end.Signalled) > 0:
			left = append(left, fmt.Sprintf("%d %q", n.PID, argv[n.PID]))
		}
	}
	if len(left) > 0 {
		t.Errorf("skein-engine left %d process(es) running after it stopped: %s; they were ended, but the Engine must stop what it starts", len(left), strings.Join(left, ", "))
	}
}

// EndDatabase ends the skein-database that runs on state, which outlives the
// Engine that started it, and fails t where it does not end. One a
// killed run leaves is the reaper's.
func EndDatabase(t *testing.T, state string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), time.Minute) // t's own has ended by its cleanups
	defer cancel()
	if _, err := databaseclient.Stop(ctx, state, proc.EndDatabase); err != nil {
		t.Errorf("the case's skein-database: %v", err)
	}
}

// PutsBackSocket has the record of the Engine's socket in state, skein's
// state folder, put back as it is now when t ends, for a case about to name
// a socket of its own there: End finds the Engine Start gave the case by
// this record. Call it after Start, whose stop then
// comes later.
func PutsBackSocket(t *testing.T, state string) {
	t.Helper()
	record := filepath.Join(state, spec.EngineSocketFolder, spec.EngineSocketRecord)
	was, err := os.ReadFile(record) //nolint:gosec // the test's own state folder
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	none := err != nil
	t.Cleanup(func() {
		if none {
			err = os.Remove(record)
		} else {
			err = os.WriteFile(record, was, 0o600) //nolint:gosec // as above
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Error(err)
		}
	})
}

// endedWithin is whether the process pid, started at born, is gone within
// wait: a later process with its pid is not it.
func endedWithin(pid int, born gp.Born, wait time.Duration) bool {
	for end := time.Now().Add(wait); ; time.Sleep(50 * time.Millisecond) {
		if now, err := gp.StartOf(pid); err != nil || !now.Equal(born) {
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// AsService starts skein-engine itself on env, as the login service that
// holds its unit loaded runs it, for a case whose fake launchctl or
// systemctl holds the unit: the fake runs no program. It is stopped by its
// saved id when t ends, or sooner by the stop returned.
func AsService(t *testing.T, dir string, env map[string]string) (stop func()) {
	t.Helper()
	return AsServiceOf(t, Beside(t), dir, env)
}

// AsServiceOf is AsService with the skein-engine at program, for a case
// whose Engine has a skein of the case's own beside it. An Engine that runs
// on env already, as the one fleet init starts by hand, is stopped first
// (End): it holds the lock, so the service's would end at once and the case
// would go on with the other. The one that answers must be the one started
// here.
func AsServiceOf(t *testing.T, program, dir string, env map[string]string) (stop func()) {
	t.Helper()
	if err := End(t, env); err != nil {
		t.Fatalf("the Engine that ran before the service's: %v\n%s", err, Output(env))
	}
	at := maps.Clone(env) // cleanups run last first: the database ends after its Engine
	t.Cleanup(func() { EndDatabase(t, stateOf(at)) })
	p := clitest.StartOther(t, program, dir, env)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := client(env).Await(ctx, time.Now().Add(30*time.Second)); err != nil {
		skipOrFail(t, err.Error()+"\n"+p.Out())
	}
	if pid, err := answers(ctx, env); err != nil || pid != p.Pid() {
		t.Fatalf("the Engine that answers is process %d (%v), want the service's, %d:\n%s", pid, err, p.Pid(), p.Out())
	}
	services.Store(env[clitest.VarState], p)
	running.Store(env[clitest.VarState], func() {
		if r := p.Stop(); r.Code != 0 {
			t.Errorf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
		}
		EndDatabase(t, stateOf(at)) // it outlives its Engine, and holds the databases' files
	})
	return func() { p.Stop() }
}

// DatabaseUp is the process and the build of the skein-database that answers on
// env's state folder, program started for t where none runs.
func DatabaseUp(ctx context.Context, t *testing.T, program, dir string, env map[string]string) (pid int, build string) {
	t.Helper()
	state := stateOf(env)
	_, held, err := databaseclient.Held(state)
	if err != nil {
		t.Fatal(err)
	}
	if !held {
		clitest.StartOther(t, program, dir, env)
	}
	p := databaseclient.At(state)
	defer p.Close()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for {
		h, err := p.Health(ctx)
		if err == nil {
			return h.PID, h.Build
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no skein-database answered: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Running is the process id of the Engine that answers on env's state folder.
func Running(t *testing.T, env map[string]string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pid, err := answers(ctx, env)
	if err != nil {
		t.Fatalf("the Engine that answers: %v\n%s", err, Output(env))
	}
	return pid
}

// answers is the process id of the Engine that answers on env's state
// folder, as it says itself.
func answers(ctx context.Context, env map[string]string) (int, error) {
	run, err := client(env).OwnRun(ctx)
	if err != nil {
		return 0, err //nolint:wrapcheck // the caller names what it asked
	}
	for _, p := range run.Processes {
		if p.Role == spec.ProcessEngine {
			return p.PID, nil
		}
	}
	return 0, errors.New("it names no process of its own")
}

// running is how the Engine last started on each state folder is stopped,
// for Stop.
var running sync.Map //nolint:gochecknoglobals // one table per process, keyed by state folder

// Stop stops the Engine that runs on env's state folder now, whether Start,
// Again or AsService started it, and fails t where it does not end cleanly;
// its skein-database ends with it, so the case may open a database's file.
// A case that loads the login unit puts the login service's in place of the one
// Start gave the case, whose own stop then stops nothing.
func Stop(t *testing.T, env map[string]string) {
	t.Helper()
	v, _ := running.Load(env[clitest.VarState])
	stop, ok := v.(func())
	if !ok {
		t.Fatalf("no Engine was started on %s", env[clitest.VarState])
	}
	stop()
}

// skipOrFail ends a test whose Engine did not start: out is what was said. A
// system with no Unix socket or no cgo skips it, any other cause fails it.
func skipOrFail(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, door.ErrNotHere.Error()) || strings.Contains(out, "built without cgo") {
		t.Skipf("skein-engine can't start on this system, and said why: %s", out)
	}
	t.Fatalf("skein-engine did not start:\n%s", out)
}

// services is the Engine each state folder's AsService last started, for
// Output.
var services sync.Map //nolint:gochecknoglobals // one table per process, keyed by state folder

// Output is what the Engine on env's state folder has said so far, in its
// log and where it ran as a service in its own output too, for a case that
// fails and wants the Engine's own words in its message: none where no
// Engine was started there.
func Output(env map[string]string) string {
	var said strings.Builder
	if v, ok := services.Load(env[clitest.VarState]); ok {
		if p, ok := v.(*clitest.Process); ok {
			said.WriteString(p.Out())
		}
	}
	for _, name := range []string{spec.EngineLogFile, spec.EnginePanicFile} {
		b, _ := os.ReadFile(filepath.Join(env[clitest.VarState], "skein", names.Engine, name)) //nolint:errcheck,gosec // a log not written says nothing; it is the test's own state folder
		said.Write(b)
	}
	return said.String()
}

// DiskOff is the line an acceptance case's machine.toml starts with: the
// disk guard's floor off, so a start never reads the free space of the
// machine the suite runs on, which its housekeeping moves. A dotted key, so
// what a case appends after it stays at the top level. A case that tests
// the floor sets [disk] itself.
const DiskOff = `disk.available = "0"`

// floorSet is a machine.toml that already sets the disk floor.
var floorSet = regexp.MustCompile(`(?m)^\s*(disk\.available\s*=|\[disk\])`)

// Machine is body as an acceptance case's machine.toml: DiskOff first.
func Machine(body string) []byte {
	return []byte(DiskOff + "\n" + body)
}

// MachineOfItsOwn puts DiskOff first in the machine.toml of the Engine a
// test starts under env, where the file sets no floor of its own.
func MachineOfItsOwn(t *testing.T, env map[string]string) {
	t.Helper()
	conf := env[clitest.VarConfig]
	if conf == "" {
		t.Fatal("the test's environment names no " + clitest.VarConfig + ", where machine.toml is")
	}
	file := filepath.Join(conf, "skein", "machine.toml")
	was, err := os.ReadFile(file) //nolint:gosec // machine.toml in the test's own config folder
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if floorSet.Match(was) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(DiskOff+"\n"+string(was)), 0o600); err != nil { //nolint:gosec // the same file
		t.Fatal(err)
	}
}

// Ledger is project's ledger on env's machine, a JSON line each, oldest
// first, as the Engine sends it: empty where nothing was recorded.
func Ledger(t *testing.T, env map[string]string, project string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var b bytes.Buffer
	if err := client(env).Ledger(ctx, project, "", &b); err != nil {
		t.Fatalf("%s's ledger: %v", project, err)
	}
	return b.String()
}

// Inbox is the notes held for project's agent on env's machine, a JSON
// line each, in the order the inbox delivers them, as the Engine keeps
// them: empty where none is held.
func Inbox(t *testing.T, env map[string]string, project, agent string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	notes, err := client(env).HeldNotes(ctx, project, event.LocalMachine(), agent)
	if err != nil {
		t.Fatalf("%s's inbox in %s: %v", agent, project, err)
	}
	var b bytes.Buffer
	for _, n := range notes {
		line, err := json.Marshal(spec.NoteOf(n))
		if err != nil {
			t.Fatal(err)
		}
		b.Write(append(line, '\n'))
	}
	return b.String()
}

// Hold holds each of notes for project's agent on env's machine, in the
// order given, as a note sent and not yet taken: the case's own notes, put
// there before the command it runs.
func Hold(t *testing.T, env map[string]string, project, agent string, notes ...spec.HeldNote) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for _, n := range notes {
		n.Project, n.Machine, n.Agent = project, event.LocalMachine(), agent
		if err := client(env).HoldNote(ctx, n); err != nil {
			t.Fatalf("hold %s for %s in %s: %v", n.ID, agent, project, err)
		}
	}
}

// Bind keeps b as its agent's binding in the Engine of env's state folder:
// the case's own, put there before the command it runs.
func Bind(t *testing.T, env map[string]string, b spec.Binding) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := client(env).PutBinding(ctx, b); err != nil {
		t.Fatalf("bind %s in %s: %v", b.Agent, b.Project, err)
	}
}

// Bound is project's agent's binding as the Engine of env's state folder
// keeps it, and whether it has one.
func Bound(t *testing.T, env map[string]string, project, agent string) (spec.Binding, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	b, err := client(env).Binding(ctx, project, agent)
	if errors.Is(err, spec.ErrNoBinding) {
		return spec.Binding{}, false
	}
	if err != nil {
		t.Fatalf("%s's binding in %s: %v", agent, project, err)
	}
	return b, true
}

// client is the Engine's client for env's state folder.
func client(env map[string]string) engineclient.Client {
	return engineclient.AtSocket(stateOf(env))
}

// stateOf is skein's state folder on env's machine.
func stateOf(env map[string]string) string { return filepath.Join(env[clitest.VarState], "skein") }

// quietFor is how long the machine's database must go unwritten before a
// case may take it as settled: past the 10 s a skein process holds its
// recorded events before it sends them (spool's batchAge), so the Engine's
// worker's first round, which up started, has landed.
const quietFor = 11 * time.Second

// Settled returns once the Engine on env has written nothing to the
// machine's database for quietFor, so a case that holds a dry run to writing
// nothing (R1) reads what the run wrote, not the worker's late events. It
// fails t where the Engine is still writing after a minute.
func Settled(t *testing.T, env map[string]string) {
	t.Helper()
	wal := filepath.Join(env[clitest.VarState], "skein", "_machine", "machine.duckdb.wal")
	mark := func() string {
		info, err := os.Stat(wal)
		if err != nil {
			return "none"
		}
		return info.ModTime().String() + " " + strconv.FormatInt(info.Size(), 10)
	}
	end := time.Now().Add(time.Minute)
	last, since := mark(), time.Now()
	for time.Since(since) < quietFor {
		if time.Now().After(end) {
			t.Fatalf("the Engine still writes %s a minute on", wal)
		}
		time.Sleep(200 * time.Millisecond)
		if now := mark(); now != last {
			last, since = now, time.Now()
		}
	}
}

// Register keeps file as project name's roster in the registry of the Engine
// of env's state folder: the case's own registration, put there before the
// command it runs.
func Register(t *testing.T, env map[string]string, name, file string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if r, err := filepath.EvalSymlinks(file); err == nil {
		file = r // as the registry holds it, its links followed: a Mac's /tmp reads as /private/tmp
	}
	e := spec.ProjectEntry{Name: name, File: file, Registered: time.Now().UTC()}
	if err := client(env).PutProject(ctx, e); err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
}

// Registered is the projects the Engine of env's state folder keeps.
func Registered(t *testing.T, env map[string]string) []spec.ProjectEntry {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	es, err := client(env).Projects(ctx)
	if err != nil {
		t.Fatalf("the registry: %v", err)
	}
	return es
}

// Ended is how the last Engine on env ended, once none holds its lock; false
// while one runs, or where none has ended.
func Ended(ctx context.Context, t *testing.T, env map[string]string) (spec.EngineStop, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := client(env).Fleets(ctx); !errors.Is(err, spec.ErrEngineDown) {
		return spec.EngineStop{}, false
	}
	stop, ran, err := engineclient.TracesAt(stateOf(env)).LastStop()
	if err != nil {
		t.Fatal(err)
	}
	return stop, ran
}
