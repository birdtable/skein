package acceptance

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// reapedUp opens the line the child prints once its Engine answers.
const reapedUp = "engine-up "

// TestTheHelperRunsOnlyWhenRerun is the run that is killed: it starts an
// Engine, names it and waits.
func TestTheHelperRunsOnlyWhenRerun(t *testing.T) { //nolint:paralleltest // only ever alone, in the run a test reruns
	if _, child := testkit.Helper(); !child {
		return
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

// An Engine a test started ends when the test binary is killed, where no
// cleanup of the test's runs: skein engine start puts the Engine out of the
// test's process tree, so nothing else ends it.
//
// What it costs when this fails: every killed or timed-out run leaves a
// skein-engine behind, each some 80 MB, until a person ends it.
func TestAKilledTestRunLeavesNoEngine(t *testing.T) {
	t.Setenv("TESTKIT_BUILDS", "") // the child builds into its own folder, as a run of its own does
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	out, err := testkit.RerunKillAt(ctx, 1<<20, reapedUp)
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
		t.Fatalf("the killed run named no Engine:\n%s", out)
	}
	engine := standin.Note(pid)
	t.Cleanup(func() { _, _ = engine.End(time.Second) }) // what a red run leaves
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for end := time.After(30 * time.Second); !engine.Gone(); {
		select {
		case <-tick.C:
		case <-end:
			t.Fatalf("the Engine, process %d, still runs 30 s after the test binary that started it was killed", pid)
		}
	}
}
