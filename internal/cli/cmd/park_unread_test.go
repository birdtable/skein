package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
)

// A stand-down an idle agent's hook has not read for the roster's
// standdown_unread_after (10m by default) no longer blocks a park; the park
// says the request went unread, how long it waited, and that the
// conversation and worktree are kept. One asked 3m ago still does.
//
// What it costs when this fails: an agent idle at its prompt takes no turn,
// so its request never settles, and the only way out is a stop and a start.
func TestAStandDownTheIdleAgentNeverReadNoLongerBlocksAPark(t *testing.T) {
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)
	path, err := stoppedFile(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	asked := func(ago time.Duration) {
		t.Helper()
		if err := plan.HoldAsleep(path, "builder", "operator", time.Now().Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}

	asked(3 * time.Minute)
	out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "asked to stand down") || p.closes() != 0 {
		t.Fatalf("a request 3m old: exit %d closes %d\n%s", code, p.closes(), out)
	}

	asked(15 * time.Minute)
	out, code = capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	if code != 0 || p.closes() != 1 || !strings.Contains(out, "went unread") || !strings.Contains(out, "15m") ||
		!strings.Contains(out, "conversation") {
		t.Fatalf("a request 15m old: exit %d closes %d\n%s", code, p.closes(), out)
	}
	if _, ok := heldParked(t); !ok {
		t.Error("not held parked")
	}
}
