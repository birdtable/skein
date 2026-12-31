package proc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein-database starts out of its starter's job, at the system's ordinary
// priority, with none of its starter's environment but the account's folders.
//
// What it costs when this fails: it ends with the pane or the job that
// started it, waits behind the builds, or keeps an agent's secrets in its
// environment for as long as it runs.
func TestTheDatabaseStartsOnItsOwn(t *testing.T) {
	t.Setenv("ACME_TOKEN", "not-for-it")
	t.Setenv("SKEIN_AGENT", "builder-2")
	d := databaseDetached("skein-database", []string{"-log-keep", "3"}, nil)
	if !d.Breakaway || !d.AllowBreakaway || !d.LeaveUnit || d.Priority != gp.PriorityReset {
		t.Errorf("it starts as %+v, want broken away, out of the unit, at the priority reset", d)
	}
	said := false
	for _, e := range d.Env {
		if strings.HasPrefix(e, "ACME_") || strings.HasPrefix(e, "SKEIN_AGENT") {
			t.Errorf("it is given %s", e)
		}
		said = said || e == spec.DatabaseDayLogEnv+"=1"
	}
	if !said {
		t.Errorf("its environment %q does not send its streams to its day log", d.Env)
	}
}

// Where systemd lets nothing leave the unit, skein-database starts inside it,
// and its log says so.
//
// What it costs when this fails: a machine with no systemd-run has no
// databases at all, or loses them with the Engine's unit and no word why.
func TestADatabaseThatCannotLeaveTheUnitStartsInIt(t *testing.T) {
	t.Parallel()
	var asked []bool
	var log strings.Builder
	_, err := startLeavingUnit(func(d gp.Detached) (gp.Tree, error) {
		asked = append(asked, d.LeaveUnit)
		if d.LeaveUnit {
			return gp.Tree{}, fmt.Errorf("%w: no systemd-run", gp.ErrNoLeaveUnit)
		}
		return gp.Tree{}, nil
	}, databaseDetached("skein-database", nil, nil), &log)
	if err != nil || !slices.Equal(asked, []bool{true, false}) || !strings.Contains(log.String(), "no systemd-run") {
		t.Errorf("err %v, asked to leave %v, want once and then not, and the log says why: %q", err, asked, log.String())
	}
}

// endsAtOnceArg is this test binary's one argument where it is run as a
// skein-database that ends as it starts (TestMain): one is given no
// environment of its starter's.
const endsAtOnceArg = "ends-at-once"

// EndDatabase ends nothing it can't show to be the process the lock names,
// and one that has gone is no failure.
//
// What it costs when this fails: a pid given to another program since ends
// that program.
func TestOnlyTheProcessTheLockNamesIsEnded(t *testing.T) {
	t.Parallel()
	for _, start := range []string{"", "Thu Jan  1 00:00:00 1970"} {
		if err := EndDatabase(os.Getppid(), start); !errors.Is(err, ErrNotThatProcess) {
			t.Errorf("a process that started %q by the lock: %v, want it left alone", start, err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ran, err := StartDatabase(exe, filepath.Join(isolate.TempDir(t), "engine", "out.log"), []string{endsAtOnceArg})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ran.Ended:
	case <-time.After(time.Minute): // a hang, not a limit
		t.Fatal("its end was not told")
	}
	if err := EndDatabase(ran.PID, "Thu Jan  1 00:00:00 1970"); err != nil && !errors.Is(err, ErrNotThatProcess) { // its pid another's by now
		t.Errorf("one that has gone: %v", err)
	}
}
