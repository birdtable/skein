package probe

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestHelperProbe is the program the tests run: this test binary, told by
// its arguments what to do: exit with a code, or sleep.
func TestHelperProbe(t *testing.T) {
	args := os.Args
	for i, a := range args {
		if a != "--" || i+1 >= len(args) {
			continue
		}
		switch args[i+1] {
		case "sleep":
			time.Sleep(time.Minute)
		case "exit":
			code, _ := strconv.Atoi(args[i+2]) //nolint:errcheck // the test's own number
			os.Exit(code)
		}
	}
}

func run(t *testing.T, timeout time.Duration, what ...string) spec.ProbeResult {
	t.Helper()
	argv := append([]string{os.Args[0], "-test.run=^TestHelperProbe$", "--"}, what...)
	return Runner{}.RunProbe(context.Background(), spec.ProbeCmd{Name: "x", Argv: argv, Dir: isolate.TempDir(t), Timeout: timeout})
}

// Test: how a probe's run ends is its outcome: exit 0 passed, any other exit
// failed with its code and its output, and a missing program, a timeout and
// an empty argv unread, which tell no agent (R9).
//
// What it costs when this fails: an agent woken for a probe that could not
// run, or a failing check that goes unsaid.
func TestARunEndsPassedFailedOrUnread(t *testing.T) {
	t.Parallel()
	if r := run(t, 30*time.Second, "exit", "0"); r.Outcome != spec.ProbePassed {
		t.Errorf("exit 0: %+v, want passed", r)
	}
	if r := run(t, 30*time.Second, "exit", "3"); r.Outcome != spec.ProbeFailed || r.Code != 3 {
		t.Errorf("exit 3: %+v, want failed, code 3", r)
	}
	if r := run(t, 30*time.Second, "exit", "1"); r.Outcome != spec.ProbeFailed {
		t.Errorf("exit 1: %+v, want passed", r)
	}
	if r := run(t, 500*time.Millisecond, "sleep"); r.Outcome != spec.ProbeUnread || r.Why == "" {
		t.Errorf("a timeout: %+v, want unread with its cause", r)
	}
	if r := (Runner{}).RunProbe(context.Background(), spec.ProbeCmd{Argv: []string{"no-such-program-here"}, Timeout: time.Second}); r.Outcome != spec.ProbeUnread {
		t.Errorf("a missing program: %+v, want unread", r)
	}
	if r := (Runner{}).RunProbe(context.Background(), spec.ProbeCmd{Timeout: time.Second}); r.Outcome != spec.ProbeUnread {
		t.Errorf("no argv: %+v, want unread", r)
	}
}

// Test: a failing run's output is capped at MaxOutput and redacted.
func TestAFailedRunsOutputIsCappedAndRedacted(t *testing.T) {
	t.Parallel()
	if got := trim(strings.Repeat("a", MaxOutput+10)); len(got) != MaxOutput {
		t.Errorf("trim kept %d bytes, want %d", len(got), MaxOutput)
	}
	j := failed(1, "to"+"ken: "+strings.Repeat("a1", 15))
	if strings.Contains(j.Output, "a1a1a1a1") {
		t.Errorf("the output kept a secret: %q", j.Output)
	}
}
