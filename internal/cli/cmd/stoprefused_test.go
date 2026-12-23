package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A stop refused over unsaved work says so first, then what the stop check
// answered, a line each, that nothing was touched and the two ways on; work
// that could not be checked says that instead, and why.
//
// What it costs when this fails: a person reads a refusal and not that their
// work is safe, or what to type.
func TestGoldenStopRefused(t *testing.T) { //nolint:paralleltest // serial: it captures stdout
	var out strings.Builder
	for _, o := range []stopOutcome{
		{Unsaved: true, Why: "1 changed path and 2 commits not pushed on main"},
		{Unsaved: true, Why: "2 changed paths not committed\n1 file the hook names\n"},
		{Unsaved: true, Unchecked: true, Why: "the worktree's changes could not be read"},
	} {
		why, code, said := causeOf(t, func() int { return endUnsaved("core-builder", o) })
		if code != ending.Code(ending.Refused) || why != reasons.CauseUnsavedWork {
			t.Errorf("%+v: exit %d, reason %q, want refused over unsaved work", o, code, why)
		}
		out.WriteString(said)
	}
	golden(t, "screen-stop-refused.txt", out.String())
}

// The lines skein gives an agent to type act when an agent types them: they
// say --apply, which an agent's command needs until v0.7.
//
// What it costs when this fails: a lead types the line it was given and is
// refused for how it was typed.
func TestTheLinesAnAgentIsGivenActForIt(t *testing.T) {
	t.Setenv("SKEIN_AGENT", "hub")
	out, _ := capture(t, func() int {
		return endUnsaved("builder", stopOutcome{Unsaved: true, Why: "1 changed path not committed"})
	})
	for _, want := range []string{"skein agent pause builder --apply\n", `skein agent send builder "save your work and stand down" --apply` + "\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("a refused stop in an agent's session lacks %q:\n%s", want, out)
		}
	}
	if got := applyFailed(0, 0, 0, []string{"builder"}).Next(); got != "try again: skein agent start builder --apply" {
		t.Errorf("a failed start in an agent's session says %q", got)
	}
}

// What the worker says of a close R3 refused reads back as it was: its why,
// and whether the work could not be checked. A refusal for another reason
// is not R3's.
//
// What it costs when this fails: a stop through the Engine calls work it
// could not read unsaved, or a refusal over nothing unsaved names it.
func TestAWorkersRefusalReadsBackAsItWas(t *testing.T) {
	t.Parallel()
	for _, o := range []stopOutcome{
		{Unsaved: true, Why: "1 changed path not committed", Code: ending.Code(ending.Refused)},
		{Unsaved: true, Unchecked: true, Why: "the worktree could not be read: no such folder", Code: ending.Code(ending.Refused)},
	} {
		if got, ok := refusedFrom(spec.EngineAction{Reason: refusedReason(o)}); !ok || got != o {
			t.Errorf("%+v reads back %+v, %v", o, got, ok)
		}
	}
	if got, ok := refusedFrom(spec.EngineAction{Reason: "now runs session 2222, not 1111, which was asked to stand down: nothing is closed"}); ok {
		t.Errorf("another session's refusal reads as unsaved work: %+v", got)
	}
}

// The first way on works as the refusal says: a pause closes the agent the
// stop left running, with its unsaved work where it was.
//
// What it costs when this fails: a person types the line skein gave them and
// is refused again.
func TestARefusedStopsAgentCanBePaused(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run and the worktree reader
	p := newProject(t, stopRoster)
	dir := p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	dryRun(t, false)
	wip := filepath.Join(dir, "wip.txt")
	if err := os.WriteFile(wip, []byte("half done"), 0o600); err != nil {
		t.Fatal(err)
	}
	tellNextRequest("acme", "builder")
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "builder   not stopped: unsaved work\n            1 changed path not committed\n            Nothing was touched.\n") || p.closes() != 0 {
		t.Fatalf("stop: exit %d closes %d\n%s", code, p.closes(), out)
	}
	if n := strings.Count(out, "1 changed path not committed"); n != 1 {
		t.Errorf("what the check answered is said %d times, want once:\n%s", n, out)
	}
	noGates(t)
	out, code = capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	if code != 0 || p.closes() != 1 {
		t.Fatalf("the pause it offers: exit %d closes %d\n%s", code, p.closes(), out)
	}
	if b, err := os.ReadFile(wip); err != nil || string(b) != "half done" {
		t.Errorf("the unsaved work: %q, %v", b, err)
	}
}
