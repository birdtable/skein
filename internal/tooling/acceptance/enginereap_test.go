package acceptance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// reapedUp opens the line the child prints once what it started answers.
const reapedUp = "engine-up "

// databaseArg has the helper start a skein-database in the Engine's place.
const databaseArg = "database"

// TestTheHelperRunsOnlyWhenRerun is the run that is killed: it starts an
// Engine, or a skein-database, names it and waits.
func TestTheHelperRunsOnlyWhenRerun(t *testing.T) { //nolint:paralleltest // only ever alone, in the run a test reruns
	args, child := testkit.Helper()
	if !child {
		return
	}
	if slices.Contains(args, databaseArg) {
		fmt.Println(reapedUp + strconv.Itoa(databaseUp(t))) //nolint:forbidigo // the child's own output, which the parent kills it at
		select {}                                           // until the kill
	}
	env := map[string]string{}
	dir := isolate.TempDir(t)
	enginetest.Start(t, dir, env)
	// A restart's Engine is one Start does not know of.
	if r := clitest.RunIn(t, dir, env, "engine", "restart"); r.Code != 0 {
		t.Fatalf("skein engine restart: code %d:\n%s", r.Code, r.Out())
	}
	fmt.Println(reapedUp + strconv.Itoa(enginetest.Running(t, env))) //nolint:forbidigo // the child's own output, which the parent kills it at
	select {}                                                        // until the kill
}

// databaseUp starts a skein-database as skein starts one, detached, and is its
// process once it answers. TestMain's reaper watches this run: a second one on
// its folder would end it, and be ended by it, before either reached the
// database.
func databaseUp(t *testing.T) int {
	t.Helper()
	if warm.beside != nil {
		t.Fatalf("no reaper watches this run: %v", warm.beside)
	}
	for _, k := range []string{clitest.VarState, clitest.VarRun} {
		t.Setenv(k, testkit.ShortDir(t)) // its socket's path is held to its length
	}
	program := enginetest.Database.Path()
	if program == "" {
		t.Fatal(enginetest.Database.Run().Stderr)
	}
	d, err := dirs.ReadHere(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	s := databaseclient.Starter{State: d.State, End: proc.EndDatabase, Start: func() (spec.EngineStarted, error) {
		ran, err := proc.StartDatabase(program, filepath.Join(d.State, names.Engine, spec.DatabasePanicFile), nil)
		pid = ran.PID
		return ran, err
	}}
	if _, err := s.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	return pid
}

// An Engine a test started ends when the test binary is killed, where no
// cleanup of the test's runs: skein engine start puts the Engine out of the
// test's process tree, so nothing else ends it.
//
// What it costs when this fails: every killed or timed-out run leaves a
// skein-engine behind, each some 80 MB, until a person ends it.
func TestAKilledTestRunLeavesNoEngine(t *testing.T) { //nolint:paralleltest // serial: gone sets a variable
	gone(t, "Engine")
}

// A skein-database a test started ends when the test binary is killed: it
// starts detached, outside the test's process tree and the Engine's.
//
// What it costs when this fails: every killed or timed-out run leaves a
// skein-database behind until a person ends it.
func TestAKilledTestRunLeavesNoDatabaseProgram(t *testing.T) { //nolint:paralleltest // serial: gone sets a variable
	gone(t, spec.DatabaseProgram, databaseArg)
}

// gone kills a run of the helper, given args, once it names the program what
// it started, and fails t where that program runs on.
func gone(t *testing.T, what string, args ...string) {
	t.Helper()
	t.Setenv("TESTKIT_BUILDS", "") // the child builds into its own folder, as a run of its own does
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	out, err := testkit.RerunKillAt(ctx, 1<<20, reapedUp, args...)
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skipf("not measured: %v", err) //nolint:forbidigo // tests.admission.5: a system testkit cannot kill a run's group on
	}
	if err != nil {
		t.Fatalf("the run to kill: %v\n%s", err, out)
	}
	_, after, found := strings.Cut(string(out), reapedUp)
	line, _, _ := strings.Cut(after, "\n")
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if !found || err != nil {
		t.Fatalf("the killed run named no %s:\n%s", what, out)
	}
	left := standin.Note(pid)
	t.Cleanup(func() { _, _ = left.End(time.Second) }) // what a red run leaves
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for end := time.After(30 * time.Second); !left.Gone(); {
		select {
		case <-tick.C:
		case <-end:
			t.Fatalf("the %s, process %d, still runs 30 s after the test binary that started it was killed", what, pid)
		}
	}
}
