package lifecycle

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// listing is a session list that answers l.
func listing(l spec.SessionListing) func(context.Context) spec.SessionListing {
	return func(context.Context) spec.SessionListing { return l }
}

// The launch check finds the agent in the session list read again:
// a live record of its session, or of its name in its folder; and a list
// or a liveness it could not read is an error, never none.
//
// What it costs when this fails: a queued start launches a second session
// of one name beside the first.
func TestTheLaunchCheckReadsTheSessionList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const s1 = "918a89bc-1111-4111-8111-111111111111"
	tri := spec.Yes
	alive := func(int, string) spec.Tri { return tri }
	dir := t.TempDir()
	check := func(l spec.SessionListing, session string) (string, error) {
		return LaunchCheck(ctx, Launch{List: listing(l), Alive: alive, Name: "hub", Dir: dir, Session: session})
	}
	rec := []spec.SessionRead{
		{Record: spec.Session{PID: 41, SessionID: s1}},
		{Record: spec.Session{PID: 52, SessionID: "0f1e2d3c-4b5a-4968-8776-655443322110", Name: "hub", Cwd: dir}},
	}
	if got, err := check(spec.SessionListing{Reads: rec}, s1); err != nil || got != "pid 41, pid 52" {
		t.Errorf("running: %q, %v", got, err)
	}
	if got, err := check(spec.SessionListing{Reads: rec[:1]}, ""); err != nil || got != "" {
		t.Errorf("a fresh start with none of its own running: %q, %v", got, err)
	}
	if _, err := check(spec.SessionListing{NoList: []string{"default: claude agents --json: exit 1"}}, s1); err == nil {
		t.Error("an unread session list answered none")
	}
	tri = spec.Unread
	if _, err := check(spec.SessionListing{Reads: rec[:1]}, s1); err == nil || !strings.Contains(err.Error(), "pid 41") {
		t.Errorf("an unread liveness: %v", err)
	}
}

// claiming is a runtime which reads a line's --resume as its session.
type claiming struct{ spec.Runtime }

func (claiming) Program() string { return "claude" }
func (claiming) Claim(argv []string) (string, string) {
	if len(argv) == 3 && argv[1] == "--resume" {
		return argv[2], ""
	}
	return "", ""
}

// table is a process table with given command lines and liveness.
type table struct {
	spec.Processes
	lines []spec.ProcArgs
	err   error
	alive spec.Tri
	asked string
}

func (t *table) Args(_ context.Context, program string) ([]spec.ProcArgs, error) {
	t.asked = program
	return t.lines, t.err
}
func (t *table) Alive(int, string) spec.Tri { return t.alive }

// The launch check reads the command lines too, so a hand-run
// `claude --resume` that wrote no record skein reads still holds the
// session; and command lines it could not read are an error, never none.
//
// What it costs when this fails: a wake resumes a session another process
// has open, and two processes append to one transcript.
func TestTheLaunchCheckReadsCommandLines(t *testing.T) { //nolint:paralleltest // serial: it registers the build's process table in spec
	ctx := context.Background()
	const s1 = "918a89bc-1111-4111-8111-111111111111"
	tb := &table{alive: spec.Yes, lines: []spec.ProcArgs{{PID: 79564, Argv: []string{"claude", "--resume", s1}}, {PID: 12, Argv: []string{"claude"}}}}
	defer spec.RegisterProcesses(tb)()
	none := listing(spec.SessionListing{})
	check := func(session string) (string, error) {
		return LaunchCheck(ctx, Launch{List: none, Alive: tb.Alive, Runtime: claiming{}, Name: "hub", Dir: "/w/hub", Session: session})
	}
	if got, err := check(s1); err != nil || got != "pid 79564" || tb.asked != "claude" {
		t.Errorf("a hand-run resume: %q, %v (asked %q)", got, err, tb.asked)
	}
	if got, err := check("0f1e2d3c-4b5a-4968-8776-655443322110"); err != nil || got != "" {
		t.Errorf("another session: %q, %v", got, err)
	}
	tb.err = errors.New("ps: no")
	if _, err := check(s1); err == nil || !strings.Contains(err.Error(), "command lines") {
		t.Errorf("unread command lines: %v", err)
	}
	tb.err = &spec.SlowRead{Took: 15 * time.Second, Bound: 15 * time.Second}
	if _, err := check(s1); err == nil || err.Error() != "the machine's claude command lines took longer than 15s to read" {
		t.Errorf("a table read past its bound: %v", err)
	}
	restore := spec.RegisterProcesses(nil)
	if _, err := check(s1); err == nil {
		t.Error("no process table answered none")
	}
	restore()
	if got, err := LaunchCheck(ctx, Launch{List: none, Alive: tb.Alive, Name: "hub", Dir: "/w/hub", Session: s1}); err != nil || got != "" {
		t.Errorf("a runtime that reads no command lines: %q, %v", got, err)
	}
}
