package probe

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Test: how a run ended is its outcome: exit 0 passed, any other exit failed
// with its code and its output, and every other end unread, which tells no
// agent (R9).
//
// What it costs when this fails: an agent woken for a probe that could not
// run, or a failing check that goes unsaid.
func TestARunEndsPassedFailedOrUnread(t *testing.T) {
	t.Parallel()
	if r := judge(proc.Result{End: proc.EndExited}, nil); r.Outcome != spec.ProbePassed {
		t.Errorf("exit 0: %+v, want passed", r)
	}
	r := judge(proc.Result{End: proc.EndExited, Code: 3, Stdout: []byte("disk full\n")}, nil)
	if r.Outcome != spec.ProbeFailed || r.Code != 3 || r.Output != "disk full" {
		t.Errorf("exit 3: %+v, want failed, code 3, its output", r)
	}
	for name, res := range map[string]spec.ProbeResult{
		"a run that ended other than by exit": judge(proc.Result{End: proc.EndNone}, nil),
		"an error of go-proc's":               judge(proc.Result{}, context.DeadlineExceeded),
	} {
		if res.Outcome != spec.ProbeUnread || res.Why == "" {
			t.Errorf("%s: %+v, want unread with its cause", name, res)
		}
	}
}

// Test: a program not found and an argv with nothing in it are unread, not a
// failure, and run nothing.
func TestAProgramNotFoundIsUnread(t *testing.T) {
	t.Parallel()
	for _, c := range []spec.ProbeCmd{
		{Argv: []string{"no-such-program-here"}, Timeout: time.Second},
		{Timeout: time.Second},
		{Argv: []string{"x"}},
	} {
		if r := (Runner{}).RunProbe(context.Background(), c); r.Outcome != spec.ProbeUnread || r.Why == "" {
			t.Errorf("%+v: %+v, want unread with its cause", c, r)
		}
	}
}

// Test: a failing run's output is redacted, then capped at MaxOutput.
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

// Test: a check that fails after writing far more than a note keeps is
// failed, not unread, and keeps the last of what it wrote.
//
// What it costs when this fails: a failing command that says much is never
// told, and one that passes so never re-arms.
func TestALoudFailureIsFailedAndKeepsItsEnd(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := (Runner{}).RunProbe(t.Context(), spec.ProbeCmd{Argv: []string{exe, loud}, Timeout: time.Minute})
	if r.Outcome != spec.ProbeFailed || r.Code != 1 || len(r.Output) > MaxOutput || !strings.HasSuffix(r.Output, "the end") {
		t.Errorf("outcome %s code %d why %q, %d bytes kept", r.Outcome, r.Code, r.Why, len(r.Output))
	}
}
