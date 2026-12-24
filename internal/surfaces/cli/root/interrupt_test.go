package root

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Ctrl-C (Ctrl+Break on Windows) ends a command that waits on its input and
// never reads its context, as a plain question does: Execute holds no
// listener that would take the signal and leave the command waiting.
func TestAnInterruptEndsACommandThatReadsNoContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	code, out, err := testkit.RerunInterrupted(ctx, 1<<16)
	if ctx.Err() != nil || errors.Is(err, testkit.ErrNotInterrupted) {
		t.Fatalf("the command was not interrupted: code %d, %v\n%s", code, err, out)
	}
	if bytes.Contains(out, []byte(ranOn)) {
		t.Errorf("the command ran on past the interrupt, code %d:\n%s", code, out)
	}
}

// ranOn is what the child says when its command ends by itself.
const ranOn = "the command ended by itself"

// TestTheHelperRunsOnlyWhenRerun is the child of the test above: the gate's
// hook in a skein session, which reads its input to the end before anything
// else, on an input that never ends. Its limit is 40 s, far past the
// interrupt's arrival.
func TestTheHelperRunsOnlyWhenRerun(t *testing.T) { //nolint:paralleltest // it replaces the process's arguments and input, in a child that runs it alone
	ownRun(t)
	if _, ok := testkit.Helper(); !ok {
		return
	}
	in, input, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"SKEIN_PROJECT", "SKEIN_AGENT"} {
		if err := os.Setenv(k, "acme"); err != nil { //nolint:usetesting // the child runs this test alone
			t.Fatal(err)
		}
	}
	// an Engine to ask, never reached: the input never ends
	hook.Engine = func(paths.Dirs) spec.EngineHook { return struct{ spec.EngineHook }{} }
	args := os.Args
	os.Stdin = in
	os.Args = []string{"skein", "hook", "claude", "PreToolUse", "gate"}
	go func() {
		// more than a pipe holds, so the write returns once the command is
		// reading: it runs, and Execute has set up all it will
		if _, err := input.Write(bytes.Repeat([]byte(" "), 1<<20)); err != nil {
			return
		}
		os.Args = args // testkit reads them to know it is the child
		_ = testkit.Ready()
	}()
	t.Fatalf("%s, with code %d", ranOn, Execute("v0.0.0", ""))
}
