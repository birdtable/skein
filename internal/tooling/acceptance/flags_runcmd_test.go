package acceptance

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// instanceName is the <kind>-<4 hex> a run named, "" for none.
func instanceName(out, kind string) string {
	return regexp.MustCompile(`\b` + kind + `-[0-9a-f]{4}\b`).FindString(out)
}

// run's dry run says it would start an instance of the kind with its task,
// and --apply starts one, named <kind>-<4 hex>, told that task (R1).
//
// What it costs when this fails: a person who looks at run's plan starts the
// agent, or an agent starts without the task it was started for.
func TestRunStartsAnInstanceOfAKindToldItsTask(t *testing.T) {
	t.Parallel()
	_, env, run := oneBuilder(t)
	dry := run("agent", "run", "reviewer", "read the diff", "--dry-run")
	if dry.Code != 0 || !strings.Contains(dry.Out(), "run: read the diff") || !strings.Contains(dry.Out(), "dry run, nothing started") || instanceName(dry.Out(), "reviewer") == "" {
		t.Fatalf("run reviewer: exit %d, want a start named reviewer-xxxx:\n%s", dry.Code, dry.Out())
	}
	if strings.Contains(calls(t, env), "new-session") {
		t.Fatalf("a dry run started a session:\n%s", calls(t, env))
	}
	r := run("agent", "run", "reviewer", "read the diff", "--apply")
	name := instanceName(r.Out(), "reviewer")
	if r.Code != 0 || name == "" || !strings.Contains(r.Out(), "started "+name) {
		t.Fatalf("run --apply: exit %d:\n%s", r.Code, r.Out())
	}
	c := calls(t, env)
	if !strings.Contains(c, "new-session -d -s tidy_"+name) || !strings.Contains(c, "read the diff") {
		t.Errorf("the instance was not started told its task:\n%s", c)
	}
}

// run takes a kind. The name of an agent, or of nothing the roster
// declares, is a usage error, and nothing starts.
//
// What it costs when this fails: run builder starts a throwaway copy of an
// agent a person meant to start, and it reports to nobody.
func TestRunOfAnAgentsNameIsAUsageError(t *testing.T) {
	t.Parallel()
	_, env, run := oneBuilder(t)
	for _, kind := range []string{"builder-1", "ghost"} {
		r := run("agent", "run", kind, "--apply")
		if r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "tidy declares no kind called "+kind+": skein kind lists them") {
			t.Errorf("run %s: exit %d, want usage naming it:\n%s", kind, r.Code, r.Out())
		}
	}
	if strings.Contains(calls(t, env), "new-session") {
		t.Errorf("a refused run started a session:\n%s", calls(t, env))
	}
}

// With no room (cap 1, the builder running) run is refused at once and says
// --wait queues it; with --wait 1s it waits that long and is refused
// expired.
//
// What it costs when this fails: a script cannot tell a run that waited
// out its time from one that was never queued, and --wait waits for ever or
// not at all.
func TestRunWithNoRoomIsRefusedAtOnceOrExpires(t *testing.T) {
	t.Parallel()
	_, env, run := oneBuilder(t)
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	started := strings.Count(calls(t, env), "new-session")

	r := run("agent", "run", "reviewer", "read the diff", "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), " refused: cap 1 reached") || !strings.Contains(r.Out(), "--wait 30m queues it") {
		t.Errorf("run with no room and no --wait: exit %d, want refused:\n%s", r.Code, r.Out())
	}
	w := run("agent", "run", "reviewer", "read the diff", "--apply", "--wait", "1s")
	if w.Code != ending.Code(ending.Refused) || !strings.Contains(w.Out(), " expired: waited 1s, cap 1 reached") {
		t.Errorf("run --wait 1s with no room: exit %d, want refused expired:\n%s", w.Code, w.Out())
	}
	if n := strings.Count(calls(t, env), "new-session"); n != started {
		t.Errorf("a refused run started a session (%d, was %d)", n, started)
	}
}

// As it stands today: a run by a SKEIN_AGENT the roster does not
// declare records no parent, and says it reports to the operator, where
// an instance should report to whoever started it.
//
// What it costs when this fails: nothing, until that is fixed; then the
// row is the one that has to move with it.
func TestRunBySomeoneOutsideTheRosterRecordsNoParentB310(t *testing.T) {
	t.Parallel()
	_, env, run := oneBuilder(t)
	env["SKEIN_AGENT"] = "stranger"
	r := run("agent", "run", "reviewer", "read the diff", "--apply")
	name := instanceName(r.Out(), "reviewer")
	if r.Code != 0 || name == "" || !strings.Contains(r.Out(), "reporting to the operator") {
		t.Fatalf("run --apply as a stranger: exit %d:\n%s", r.Code, r.Out())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	in, ok, err := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein")).Instance(ctx, "tidy", name)
	if err != nil || !ok {
		t.Fatalf("%s's instance: kept %v, %v", name, ok, err)
	}
	if in.Parent != "" {
		t.Errorf("a run from outside the roster: the recorded parent is today's empty one, got %+v", in)
	}
}
