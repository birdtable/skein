package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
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
	if r := run("agent", "start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	// the stand-in's session runs in a process of its own; its hook would
	// have recorded it at the session's start
	pid, err := strconv.Atoi(strings.TrimSpace(readFile(filepath.Join(env["SKEIN_FAKE_TMUX_DIR"], "sessions", "tidy_builder", "pid"))))
	if err != nil {
		t.Fatalf("builder's process: %v", err)
	}
	builder := standin.Note(pid)
	start, err := proc.Start(pid)
	if err != nil {
		t.Fatalf("the start of builder's process %d: %v", pid, err)
	}
	enginetest.Bind(t, env, spec.Binding{Schema: 2, Project: "tidy", Agent: "builder", SessionID: launchedSession(t, env, "tidy", "builder"),
		PID: &pid, PIDStart: start, Source: "startup", At: time.Now()})
	f := eventsFleet{env: env, run: run, log: keptByTheEngine(t, dir, env, run)}
	client := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	// whys is what woke each round of tidy's loop, once done takes them
	whys := func(what string, done func([]string) bool) []string {
		t.Helper()
		for {
			own, err := client.OwnRun(ctx)
			var got []string
			for _, p := range own.Processes {
				if p.Fleet == "tidy" {
					for _, r := range p.Rounds {
						got = append(got, r.Why)
					}
				}
			}
			if err == nil && done(got) {
				return got
			}
			select {
			case <-ctx.Done():
				t.Fatalf("%s: the loop's rounds ran for %q: %v", what, got, err)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	// lead's own round first: a round is named for the first event it runs
	// for, and an end within the gap after the round before joins that one
	first := whys("lead's round", func(got []string) bool { return strings.Contains(strings.Join(got, "\n"), "changed: lead") })

	since := len(f.ledger(t))
	if err := builder.Signal(os.Kill); err != nil { // SIGKILL on Unix, TerminateProcess on Windows
		t.Fatalf("killing builder's process %d: %v", pid, err)
	}
	after := whys("builder's process was killed", func(got []string) bool {
		return strings.Contains(strings.Join(got, "\n"), "the process of builder ended")
	})
	for _, why := range after[min(len(first), len(after)):] {
		if strings.Contains(why, "safety round") {
			t.Errorf("a safety round ran, so the test proves nothing: %q", after)
		}
	}
	f.row(t, since, "the round for builder's end", func(l ledger.Line) bool {
		return l.Action == ledger.Watch && strings.Contains(l.Reason, "the process of builder ended")
	})
}
