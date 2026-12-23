package launchertest_test

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/launcher/launchertest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// listAllRow runs the listall row over a fake in mode and returns what it
// reported as failed.
func listAllRow(t *testing.T, mode fake.Mode) []string {
	t.Helper()
	f := fake.New()
	f.Mode = mode
	c := launchertest.Case{
		Launcher: f,
		Command:  spec.Command{Argv: []string{"claude"}},
		Outside: func(_ context.Context, name string) error {
			f.AddOutside(launchertest.Project, name, name)
			return nil
		},
	}
	r := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		launchertest.ListAll(r, c)
	}()
	<-done
	return r.failed
}

// The fake lists a session skein did not start in ListAll, and the
// one skein started once.
//
// What it costs when this fails: the machine cap counts a launcher's
// sessions wrong, and the tests above the launchers run against a fake that
// breaks the promise the real ones are held to.
func TestListAllHoldsEverySessionOnceInTheFake(t *testing.T) {
	t.Parallel()
	if failed := listAllRow(t, fake.Keeps); len(failed) != 0 {
		t.Fatalf("the listall row over the fake that keeps the contract: %q, want green", failed)
	}
}

// Under HidesOutside the row is red, naming the session skein did
// not start, and under ListsTwice it is red naming the one skein started.
//
// What it costs when this fails: a launcher that leaves outside sessions
// out of ListAll, or counts its own twice, passes the contract, and the
// machine cap is wrong with every launcher green.
func TestListAllSeesRedUnderHiddenAndDoubledSessions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		mode fake.Mode
		want string
	}{
		{fake.HidesOutside, "did not start 0 times"},
		{fake.ListsTwice, "started 2 times"},
	} {
		failed := strings.Join(listAllRow(t, c.mode), "\n")
		if !strings.Contains(failed, c.want) {
			t.Errorf("the listall row under mode %d: %q, want it red with %q", c.mode, failed, c.want)
		}
	}
}

// A launcher that says it leaves outside sessions out is red when its
// ListAll holds one, and green when it does not and Outside names it.
//
// What it costs when this fails: the row passes a launcher whatever it says
// of itself.
func TestListAllHoldsALauncherToLeavingOutsideOut(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		mode fake.Mode
		want string
	}{
		{fake.Keeps, "says it leaves out"},
		{fake.HidesOutside, ""},
	} {
		f := fake.New()
		f.Mode = c.mode
		r := &recorder{TB: t}
		done := make(chan struct{})
		go func() {
			defer close(done)
			launchertest.ListAll(r, launchertest.Case{
				Launcher:      f,
				Command:       spec.Command{Argv: []string{"claude"}},
				LeavesOutside: true,
				Outside: func(_ context.Context, name string) error {
					f.AddOutside(launchertest.Project, name, name)
					return nil
				},
			})
		}()
		<-done
		if got := strings.Join(r.failed, "\n"); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("mode %d: %q, want %q", c.mode, got, c.want)
		}
	}
}
