package proc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Args keeps the lines of the program named, by its base name, and no other:
// a shell whose line carries the program's words is not the program, and a
// word with a space stays one, as the process was handed it.
func TestArgsKeepOnlyTheProgram(t *testing.T) {
	t.Parallel()
	lines := []gp.Cmdline{
		{Pid: 41, Argv: []string{"/box/acme/bin/claude", "--resume", "/box/acme/a b/918a89bc.jsonl", "--name=hub"}},
		{Pid: 52, Argv: []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110"}},
		{Pid: 63, Argv: []string{"/box/bin/zsh", "-c", "claude --resume 918a89bc-1111-4111-8111-111111111111"}},
		{Pid: 74, Argv: []string{"/box/bin/claudette", "--name=hub"}},
		{Pid: 85, Argv: []string{"/acme/bin/" + strings.ToUpper(gp.LocalFileName("claude")), "-r", "x"}},
		{Pid: 96},
	}
	got, err := argsOf(lines, nil, "claude")
	if err != nil {
		t.Fatal(err)
	}
	if pids := pidsOf(got); !slices.Equal(pids, []int{41, 52, 85}) || got[0].Argv[2] != "/box/acme/a b/918a89bc.jsonl" {
		t.Fatalf("%+v", got)
	}
	if _, err := argsOf(nil, nil, "claude"); err == nil {
		t.Error("an empty listing read as no claude running")
	}
}

// A process go-proc's budget left out of the listing reads unknown, never not
// running: a listing cut at ErrCmdlinesBudget is an error that says so, and
// none of the lines read before it are handed on, though the claude past the
// cut is the one a start would collide with.
//
// What it costs when this fails: a machine whose command lines pass 64 MiB
// starts a second claude into a session a live one holds, and two processes
// write one transcript (R4).
func TestALeftOutProcessReadsUnknownNeverNotRunning(t *testing.T) {
	t.Parallel()
	read := []gp.Cmdline{{Pid: 12, Argv: []string{"claude", "--resume", "a"}}}
	got, err := argsOf(read, fmt.Errorf("listing: %w", gp.ErrCmdlinesBudget), "claude")
	if !errors.Is(err, gp.ErrCmdlinesBudget) || got != nil {
		t.Fatalf("a cut listing: %+v, %v; want no lines and the budget's error", got, err)
	}
	if _, err := argsOf(read, errors.ErrUnsupported, "claude"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("a listing's own error: %v", err)
	}
}

// A process go-proc could not read in time (its bound is a second a pid) is
// unknown, never absent, and the refusal says so in plain words with its pid.
//
// What it costs when this fails: a start goes ahead beside a claude whose
// command line stalled, and two processes write one transcript (R4); or it
// refuses with a bare library error nobody can act on.
func TestAnUnreadPidReadsUnknownAndSaysSo(t *testing.T) {
	t.Parallel()
	read := []gp.Cmdline{{Pid: 12, Argv: []string{"claude", "--resume", "a"}}}
	unread := &gp.CmdlinesUnreadError{Pids: []int{4242}}
	got, err := argsOf(read, unread, "claude")
	if got != nil || !errors.Is(err, gp.ErrCmdlinesUnread) {
		t.Fatalf("%+v, %v; want no lines and the unread error", got, err)
	}
	if msg := err.Error(); !strings.Contains(msg, "4242") || !strings.Contains(msg, "unknown") || !strings.Contains(msg, "claude") {
		t.Errorf("the refusal does not say which pid is unknown: %q", msg)
	}
}

// An npm install of claude runs as node with the package's cli.js in
// its arguments, by the shim or by hand: that line counts, from cli.js on, so
// the runtime reads its flags; a plain node does not.
//
// What it costs when this fails: a start misses a claude already holding a
// session, and two processes open one transcript (R4).
func TestANodeLineCountsOnlyWithClaudesEntry(t *testing.T) {
	t.Parallel()
	node := gp.LocalFileName("node")
	cli := `\acme\npm\node_modules\@anthropic-ai\claude-code\cli.js`
	got, ok := programLine([]string{"/acme/node js/" + node, "--no-warnings", cli, "--resume", "x"}, "claude")
	if !ok || len(got) != 3 || got[0] != cli || got[1] != "--resume" {
		t.Errorf("a node line with claude's cli.js: %q %v", got, ok)
	}
	for _, argv := range [][]string{
		{node, "server.js"},
		{"node", "/x/node_modules/@anthropic-ai/claude-code-other/cli.js"},
		{node},
		{"/box/bin/sh", "/x/node_modules/@anthropic-ai/claude-code/cli.js"},
	} {
		if got, ok := programLine(argv, "claude"); ok {
			t.Errorf("%q counted as claude's: %q", argv, got)
		}
	}
	for name, want := range map[string]bool{gp.LocalFileName("claude"): true, strings.ToUpper(gp.LocalFileName("claude")): true, "claude": true, gp.LocalFileName("claude-code"): false, node: false} {
		if isImage(name, "claude") != want {
			t.Errorf("isImage(%q, claude) = %v", name, !want)
		}
	}
	if !isImage("/box/Skein Engine", spec.EngineProgram) || isImage("/box/Skein Database", spec.EngineProgram) {
		t.Error("the Engine is not told by the name a person is shown")
	}
}

// Args reads this machine's own listing through go-proc: this test binary is
// found by its own name, with its pid and its arguments, on every system.
//
// What it costs when this fails: every start and up is refused for the
// machine's claude command lines, so no agent starts (launch_check.go).
func TestArgsFindThisProcess(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Args(t.Context(), gp.LocalProgramName(exe))
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(got, func(a spec.ProcArgs) bool { return a.PID == os.Getpid() }); i < 0 || len(got[i].Argv) != len(os.Args) {
		t.Errorf("this process (%d) is not among %+v", os.Getpid(), got)
	}
}

// pidsOf are the pids of got, in order.
func pidsOf(got []spec.ProcArgs) []int {
	pids := make([]int, 0, len(got))
	for _, a := range got {
		pids = append(pids, a.PID)
	}
	return pids
}

// A listing that stalls past its bound ends with Args' context, and is said
// as the bound it ran past, never as a context's words; a caller's own end
// is the caller's.
//
// It fails when nothing ends the stalled listing: "Args returned with the
// listing still running", a read left behind each start on a loaded machine.
//
// What it costs when this fails: a start on a loaded machine leaves a
// stalled listing running past it, or waits on one forever, or its refusal
// says "context deadline exceeded".
func TestAStalledListingEndsWithTheContextAndSaysTheBound(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's listing and bound
	was, wait := cmdlines, argsWait
	defer func() { cmdlines, argsWait = was, wait }()
	ended := make(chan struct{}, 2)
	cmdlines = func(ctx context.Context) ([]gp.Cmdline, error) {
		<-ctx.Done() // a table that stalls until its listing's context ends
		ended <- struct{}{}
		return nil, errors.Join(&gp.CmdlinesUnreadError{Pids: []int{4242}}, ctx.Err())
	}
	argsWait = 50 * time.Millisecond
	_, err := Args(t.Context(), "claude")
	if len(ended) != 1 {
		t.Error("Args returned with the listing still running")
	}
	slow, ok := errors.AsType[*spec.SlowRead](err)
	if !ok || err.Error() != "took longer than 50ms to read" || slow.Took < argsWait {
		t.Errorf("a stalled listing: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Args(ctx, "claude"); errors.As(err, new(*spec.SlowRead)) || !errors.Is(err, context.Canceled) {
		t.Errorf("a caller's end: %v", err)
	}
}
