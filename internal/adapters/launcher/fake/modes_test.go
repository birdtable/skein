package fake_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/launcher/launchertest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// #2374: under WrongPID the suite's start row is red, naming pid 1, and
// under Keeps the same row is green, so the red is the mode's.
//
// What it costs when this fails: the pid row passes whatever pid a
// launcher names, and skein reads and signals the wrong process for a
// session with every launcher green.
func TestTheSuiteSeesRedUnderWrongPID(t *testing.T) {
	t.Parallel()
	if failed := row(t, launchertest.Start, fake.Keeps); len(failed) != 0 {
		t.Fatalf("the start row over the fake that keeps the contract: %q, want green", failed)
	}
	failed := row(t, launchertest.Start, fake.WrongPID)
	if !strings.Contains(strings.Join(failed, "\n"), "the launcher names pid 1 for") {
		t.Errorf("the start row over a fake naming pid 1: %q, want it red naming pid 1", failed)
	}
}

// #2374: under CloseUnsettled the suite's close row is red: the stop with
// no proof was not refused, and the session was let go. Under Keeps the
// same row is green.
//
// What it costs when this fails: a launcher that closes a session which
// has not stood down passes the contract, and a stop loses unpushed work
// (R3).
func TestTheSuiteSeesRedUnderCloseUnsettled(t *testing.T) {
	t.Parallel()
	if failed := row(t, launchertest.Closes, fake.Keeps); len(failed) != 0 {
		t.Fatalf("the close row over the fake that keeps the contract: %q, want green", failed)
	}
	failed := row(t, launchertest.Closes, fake.CloseUnsettled)
	all := strings.Join(failed, "\n")
	if !strings.Contains(all, "a close of a dirty session") || !strings.Contains(all, "a refused close left") {
		t.Errorf("the close row over a fake that closes unsettled: %q, want it red at the refusal and at the session kept", failed)
	}
}

// row runs one of the suite's rows over a fresh fake in mode and is what
// the row failed, kept rather than reported.
func row(t *testing.T, r func(testing.TB, launchertest.Case), mode fake.Mode) []string {
	t.Helper()
	f := fake.New()
	f.Mode = mode
	c := launchertest.Case{
		Launcher: f,
		Command:  spec.Command{Argv: []string{"claude"}},
		PID:      f.PID,
		Runs:     f.RunsAs,
	}
	rec := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r(rec, c)
	}()
	<-done
	return rec.failed
}

// recorder is a testing.TB whose failures are kept, not reported: the
// suite's verdict on a fake made to break the contract.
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
