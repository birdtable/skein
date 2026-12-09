package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// hunt runs the stress tool with this test binary as go, on pkg, count times.
func hunt(t *testing.T, pkg string, count string, more ...string) (string, int) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	args := append([]string{"-test", "TestX", "-pkg", pkg, "-count", count, "-go", exe, "-burners", "0", "-force"}, more...)
	code := run(context.Background(), args, &out, &errs)
	return out.String(), code
}

// The counts line says the passes, the failures and the runs, with the load it saw, and a hunt
// where every run passes is exit 0.
//
// What it costs when this fails: a fix is shown by a line that miscounts, and a flake is called
// fixed on 3 of 10.
func TestAHuntOfPassingRunsSaysSoAndExitsZero(t *testing.T) {
	t.Setenv("STRESS_FAKE_DIR", isolate.TempDir(t))
	out, code := hunt(t, "./pass", "4")
	if code != 0 || !strings.HasPrefix(out, "stress TestX ./pass: pass 4, fail 0 of 4, load ") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// A failing run is counted, not stopped at: every run is made, each distinct message is printed
// once with how many runs hit it, and the exit is 1.
//
// What it costs when this fails: a fix is shown by "no failure yet" instead of 10 of 10.
func TestAHuntCountsEveryFailureAndPrintsEachMessageOnce(t *testing.T) {
	t.Setenv("STRESS_FAKE_DIR", isolate.TempDir(t))
	out, code := hunt(t, "./two", "6")
	if code != 1 || !strings.Contains(out, "pass 0, fail 6 of 6, load ") || !strings.Contains(out, "  4× first\n") || !strings.Contains(out, "  2× second\n") {
		t.Errorf("exit %d\n%s", code, out)
	}
	t.Setenv("STRESS_FAKE_DIR", isolate.TempDir(t))
	out, code = hunt(t, "./flaky", "6")
	if code != 1 || !strings.Contains(out, "pass 3, fail 3 of 6, load ") || !strings.Contains(out, "  3× the queue is empty\n") {
		t.Errorf("a flaky test: exit %d\n%s", code, out)
	}
}

// A run that could not be read, a test that does not exist, a package that does not build, a
// program that is not there, is exit 4 with the reason, and never a pass.
//
// What it costs when this fails: a typo in the test's name proves a flake fixed.
func TestARunThatCannotBeReadIsNeverAPass(t *testing.T) {
	t.Setenv("STRESS_FAKE_DIR", isolate.TempDir(t))
	for _, c := range []struct{ pkg, why string }{
		{"./notest", "no such test in the package"},
		{"./nobuild", "the package did not build"},
	} {
		out, code := hunt(t, c.pkg, "3")
		if code != 4 || !strings.Contains(out, "pass 0, fail 0 of 3") || !strings.Contains(out, ", unread 3") || !strings.Contains(out, "unread: run 1: "+c.why) {
			t.Errorf("%s: exit %d\n%s", c.pkg, code, out)
		}
	}
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"-test", "TestX", "-pkg", "./pass", "-go", "/no/such/go", "-burners", "0", "-force"}, &out, &errs)
	if code != 4 || strings.Contains(out.String(), "pass 1") {
		t.Errorf("no go program: exit %d\n%s%s", code, out.String(), errs.String())
	}
}

// The hunt's time bounds it: runs not started when it ends are unread, counted in the line, and
// the exit is 4, not 0.
//
// What it costs when this fails: a hunt cut short reads as a clean 3 of 3.
func TestARunOutOfTimeLeavesTheRestUnread(t *testing.T) {
	t.Setenv("STRESS_FAKE_DIR", isolate.TempDir(t))
	out, code := hunt(t, "./hang", "5", "-timeout", "300ms")
	if code != 4 || !strings.Contains(out, "pass 0, fail 0 of 5") || !strings.Contains(out, ", unread 5") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// A refused start (a load above the limit without -force), and a usage the tool does not take, say
// so on stderr and run nothing.
//
// What it costs when this fails: the shared Mac is loaded further by a hunt nobody meant to start.
func TestTheLoadLimitAndBadUsageRefuseBeforeAnyRun(t *testing.T) {
	t.Parallel()
	var out, errs bytes.Buffer
	if _, err := systemLoad(); err != nil {
		t.Log("this system keeps no load average, so nothing is refused for it")
	} else if code := run(context.Background(), []string{"-test", "TestX", "-pkg", "./pass", "-max-load", "0", "-go", "/no/go"}, &out, &errs); code != 4 || !strings.Contains(errs.String(), "nothing starts") || out.Len() != 0 {
		t.Errorf("above the limit: exit %d\n%s%s", code, out.String(), errs.String())
	}
	for _, args := range [][]string{{"-pkg", "./pass"}, {"-test", "TestX", "-pkg", "../x"}, {"-test", "TestX", "-pkg", "./x", "-count", "0"}, {"-test", "x y", "-pkg", "./x"}} {
		out.Reset()
		if code := run(context.Background(), args, &out, &errs); code != 2 || out.Len() != 0 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

// The loader runs one goroutine a burner and every one ends when its context does; a parent that
// is gone stops it as well.
//
// What it costs when this fails: burners outlive the hunt and the Mac goes to load 52.
func TestTheLoaderEndsWithItsContextAndWithItsParent(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	b := Burn(ctx, 3, 1)
	if got := b.Running(); got != 3 {
		t.Errorf("%d burners running, want 3", got)
	}
	cancel()
	b.Wait()
	if got := b.Running(); got != 0 {
		t.Errorf("%d burners left after the context ended", got)
	}

	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	b = Burn(ctx, 2, 0.5)
	ppid := make(chan int, 1)
	ppid <- 100
	pid := func() int {
		select {
		case v := <-ppid:
			ppid <- v
			return v
		default:
			return 1
		}
	}
	WatchParent(ctx, cancel, pid, 5*time.Millisecond)
	<-ppid
	ppid <- 1 // the parent became init: gone
	done := make(chan struct{})
	go func() { b.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the burners ran on after their parent was gone")
	}
}
