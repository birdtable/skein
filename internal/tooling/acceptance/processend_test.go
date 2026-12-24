package acceptance

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// An agent's process killed under the real binary is seen through the
// system's notice of its end: the fleet's loop runs a round for that
// agent, with the safety round an hour away and no hook telling of it, and
// the fleet's ledger names it.
//
// What it costs when this fails: an agent that crashes is down, and holds
// its place under the cap, until the safety round.
func TestAKilledAgentIsSeenWithNoSafetyRound(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	leadFleet(t, dir, env, run, "", "every = \"1h\"\n")
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	// the stand-in's session runs in a process of its own; its hook would
	// have recorded it at the session's start
	pid, err := strconv.Atoi(strings.TrimSpace(readFile(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", "tidy_builder-1", "pid"))))
	if err != nil {
		t.Fatalf("builder-1's process: %v", err)
	}
	builder := standin.Note(pid)
	start, err := proc.Start(pid)
	if err != nil {
		t.Fatalf("the start of builder-1's process %d: %v", pid, err)
	}
	enginetest.Bind(t, env, spec.Binding{Schema: 2, Project: "tidy", Agent: "builder-1", SessionID: launchedSession(t, env, "tidy", "builder-1"),
		PID: &pid, PIDStart: start, Source: "startup", At: time.Now()})
	f := eventsFleet{env: env, run: run, log: keptByTheEngine(t, dir, env, run)}
	// a round is named for the first event it runs for, so nothing may be owed
	// a round when builder is killed, or its end joins that one unnamed: lead's
	// start has had its round, whatever that was named, and no other follows
	f.row(t, 0, "lead's start", startOf("lead"))
	started := slices.IndexFunc(f.ledger(t), startOf("lead"))
	f.row(t, started, "a round after lead's start", func(l ledger.Line) bool { return l.Action == ledger.Watch })
	f.quiet(t)

	since := f.wakes(t, "the process of builder-1 ended", func() {
		if err := builder.Signal(os.Kill); err != nil { // SIGKILL on Unix, TerminateProcess on Windows
			t.Fatalf("killing builder-1's process %d: %v", pid, err)
		}
	})
	for _, l := range f.ledger(t)[since:] {
		if l.Action == ledger.Watch && strings.Contains(l.Reason, "safety round") {
			t.Errorf("a safety round ran, so the test proves nothing:\n%s", f.said(t, since))
		}
	}
}
