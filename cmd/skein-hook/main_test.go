package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/app/hookask"
)

// childVar makes this test program stand in for skein, as handOff starts
// it: it writes its hook line, the ask it was handed and its stdin, and
// exits 5.
const childVar = "HOOKTEST_STAND_IN"

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own. Started as skein
// by a test (childVar), it is that stand-in.
func TestMain(m *testing.M) {
	if os.Getenv(childVar) == "1" || (len(os.Args) > 1 && os.Args[1] == "hook") { // a hook line is never a test run's
		in, _ := io.ReadAll(os.Stdin)
		fmt.Printf("%s|%s|%s", strings.Join(os.Args[1:], " "), os.Getenv(hookask.EnvAsked), in) //nolint:forbidigo // the stand-in's stdout is what the test reads
		fmt.Fprint(os.Stderr, "stood in")                                                       //nolint:forbidigo // and its stderr
		os.Exit(5)
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// skein is handed the ask this program made, and never one it was started
// with: a variable the session carried is no answer of the Engine's.
//
// What it costs when this fails: a session whose environment names an ask
// has skein's hook answer every tool call alone, its guards open.
func TestSkeinIsHandedOnlyTheAskThisProgramMade(t *testing.T) {
	t.Parallel()
	forged := hookask.EnvAsked + `={"cause":"slow"}`
	env := handEnv([]string{"HELD=1", forged, hookask.EnvLook + "=1"}, nil)
	if !slices.Equal(env, []string{"HELD=1"}) {
		t.Errorf("no ask made: %q", env)
	}
	h := &hookask.Handed{ID: "q1", Cause: hookask.CauseDown, By: time.Unix(1700000000, 0)}
	env = handEnv([]string{forged, "HELD=1"}, h)
	var asked []string
	for _, kv := range env {
		if strings.HasPrefix(kv, hookask.EnvAsked+"=") {
			asked = append(asked, kv)
		}
	}
	if len(asked) != 1 || asked[0] != hookask.EnvAsked+"="+h.Encode() {
		t.Errorf("an ask made: %q", asked)
	}
}

// skein beside it is run on the same hook line, with the payload on its
// stdin and the ask handed in its environment, and its streams and its exit
// status are this program's.
//
// What it costs when this fails: every event the small program does not
// answer itself, an Engine that is down among them, is lost.
func TestSkeinRunsOnTheSameLineWithThePayload(t *testing.T) { //nolint:paralleltest // serial: it swaps this process's stdout and stderr for the child's
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, errw := capture(t)
	h := &hookask.Handed{ID: "q1", Cause: hookask.CauseDown, By: time.Unix(1700000000, 0)}
	code := handOff(self, nil, []string{"hook", "claude", "PreToolUse", "gate"}, handEnv(append(testkit.Clean(os.Environ()), childVar+"=1"), h), strings.NewReader(`{"tool_name":"Bash"}`))
	said, warned := out(), errw()
	if code != 5 || said != "hook claude PreToolUse gate|"+h.Encode()+`|{"tool_name":"Bash"}` || warned != "stood in" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, said, warned)
	}
}

// With no skein beside it (go install of this program alone, a release
// missing a file), a tool call is refused with why, as a hook that fails
// closed is, and any other event passes (R9).
//
// What it costs when this fails: an Engine that is down lets every tool
// call through, since nothing is left to refuse it.
func TestWithNoSkeinBesideItAToolCallIsRefused(t *testing.T) { //nolint:paralleltest // serial: it swaps this process's stderr
	missing := errors.New("no skein here")
	_, errw := capture(t)
	h := &hookask.Handed{Cause: hookask.CauseDown, By: time.Now().Add(time.Minute)}
	if code := handOff("", missing, []string{"hook", "claude", "PreToolUse"}, handEnv(nil, h), strings.NewReader("{}")); code != 2 {
		t.Errorf("a tool call: exit %d, want 2, refused", code)
	}
	if said := errw(); !strings.Contains(said, "refused") || !strings.Contains(said, "no skein here") {
		t.Errorf("a tool call refused saying %q", said)
	}
	if code := handOff("", missing, []string{"hook", "claude", "Stop"}, handEnv(nil, h), strings.NewReader("{}")); code != 0 {
		t.Errorf("a stop: exit %d, want 0", code)
	}
}

// What it costs when this fails: nobody can tell which release's hook program
// lies beside skein after an update.
func TestItSaysItsBuild(t *testing.T) {
	t.Parallel()
	if got := versionLine("v9.9.9", "abc1234"); got != "skein-hook v9.9.9 (abc1234)" {
		t.Errorf("a release's: %q", got)
	}
}

// capture points this process's stdout and stderr at pipes until the test
// ends, and gives each one's text so far, read once its writer is closed.
func capture(t *testing.T) (out, errw func() string) {
	t.Helper()
	pipe := func(f **os.File) func() string {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		kept := *f
		*f = w
		var b bytes.Buffer
		done := make(chan struct{})
		go func() { _, _ = io.Copy(&b, r); close(done) }()
		closed := false
		end := func() {
			if !closed {
				closed = true
				*f = kept
				_ = w.Close()
				<-done
			}
		}
		t.Cleanup(end)
		return func() string { end(); return b.String() }
	}
	return pipe(&os.Stdout), pipe(&os.Stderr) //nolint:forbidigo // handOff gives skein this process's own streams, which the test reads
}
