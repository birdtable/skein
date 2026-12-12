package lifecycle_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// plain is a launcher that runs nothing beside a session: the fake's
// Launcher methods alone.
type plain struct{ spec.Launcher }

// A start's setup step runs as skein warm --apply in the new worktree,
// beside the agent's session on the launcher the router picks, and is
// marked under way first, so the agent's brief says it runs. A launcher
// that runs nothing beside a session, or a Beside that fails, leaves no
// mark and says what to run by hand.
//
// What it costs when this fails: a fresh worktree's install never runs,
// or the brief says an install runs that never started.
func TestASetupStepRunsBesideTheSessionMarkedUnderWay(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	now := func() time.Time { return at }
	s := workspace.Setup{Project: "acme", Agent: "builder-2", Repo: "acme/shop", Dir: "/w/builder-2"}
	agentDir, err := d.Agent("acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	record := warmed.RecordFile(agentDir, "acme/shop")
	tm := fakelauncher.New()
	m := &lifecycle.Mux{Default: "fake", By: map[string]spec.Launcher{"fake": tm}}
	h, err := m.Start(t.Context(), "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if err := lifecycle.SetupBeside(m, d, now)(t.Context(), h, s); err != nil {
		t.Fatal(err)
	}
	last := tm.Calls[len(tm.Calls)-1]
	if !strings.HasPrefix(last, "beside builder-2 in /w/builder-2: ") || !strings.HasSuffix(last, " warm --apply --again") || !filepath.IsAbs(strings.Fields(last)[4]) {
		t.Errorf("the run beside: %q", last)
	}
	if since, on := warmed.Running(record); !on || !since.Equal(at) {
		t.Errorf("the mark: %v %v", since, on)
	}
	if err := warmed.DoneRunning(record); err != nil {
		t.Fatal(err)
	}
	if err := lifecycle.SetupBeside(plain{tm}, d, now)(t.Context(), h, s); err == nil || !strings.Contains(err.Error(), "runs nothing beside a session: run skein warm --apply in /w/builder-2") {
		t.Errorf("a launcher with no Beside: %v", err)
	}
	tm.Fail["beside"] = errors.New("no server")
	if err := lifecycle.SetupBeside(tm, d, now)(t.Context(), h, s); err == nil {
		t.Error("a Beside that failed was not said")
	}
	if _, on := warmed.Running(record); on {
		t.Error("a run that never started is marked under way")
	}
}
