package lifecycle_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// plain is a launcher that runs nothing beside a session: the fake's
// Launcher methods alone.
type plain struct{ spec.Launcher }

// A start's setup step runs as skein warm --apply in the new worktree,
// beside the agent's session on the launcher the router picks, and is
// marked under way first, so the agent's brief says it runs. A launcher
// that runs nothing beside a session says what to run by hand and marks
// nothing, and a Beside that fails takes its mark back.
//
// What it costs when this fails: a fresh worktree's install never runs,
// or the brief says an install runs that never started.
func TestASetupStepRunsBesideTheSessionMarkedUnderWay(t *testing.T) {
	t.Parallel()
	s := workspace.Setup{Project: "acme", Agent: "builder-2", Repo: "acme/shop", Dir: "/w/builder-2"}
	var marks []string
	mark := func(got workspace.Setup) (func() error, error) {
		marks = append(marks, "mark "+got.Agent+" "+got.Repo)
		return func() error { marks = append(marks, "undo "+got.Agent); return nil }, nil
	}
	tm := fakelauncher.New()
	m := &lifecycle.Mux{Default: "fake", By: map[string]spec.Launcher{"fake": tm}}
	h, err := m.Start(t.Context(), "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if err := lifecycle.SetupBeside(m, mark)(t.Context(), h, s); err != nil {
		t.Fatal(err)
	}
	last := tm.Calls[len(tm.Calls)-1]
	if !strings.HasPrefix(last, "beside builder-2 in /w/builder-2: ") || !strings.HasSuffix(last, " warm --apply --again") || !filepath.IsAbs(strings.Fields(last)[4]) {
		t.Errorf("the run beside: %q", last)
	}
	if strings.Join(marks, "; ") != "mark builder-2 acme/shop" {
		t.Errorf("marks: %q", marks)
	}
	if err := lifecycle.SetupBeside(plain{tm}, mark)(t.Context(), h, s); err == nil || !strings.Contains(err.Error(), "runs nothing beside a session: run skein warm --apply in /w/builder-2") {
		t.Errorf("a launcher with no Beside: %v", err)
	}
	tm.Fail["beside"] = errors.New("no server")
	if err := lifecycle.SetupBeside(tm, mark)(t.Context(), h, s); err == nil {
		t.Error("a Beside that failed was not said")
	}
	if strings.Join(marks, "; ") != "mark builder-2 acme/shop; mark builder-2 acme/shop; undo builder-2" {
		t.Errorf("marks after a failed Beside: %q", marks)
	}
}

// The setup check reads the record of the agent's own repo's step, and
// passes an agent whose repo declares none without reading anything.
//
// What it costs when this fails: a seat is held for another repo's failed
// install, or every start reads a record no step writes.
func TestTheSetupCheckReadsTheAgentsOwnRepo(t *testing.T) {
	t.Parallel()
	f := &formation.Formation{
		Agents: []formation.Agent{{Name: "builder-2", Repo: "acme/shop"}, {Name: "scout", Repo: "acme/docs"}},
		Repos:  map[string]formation.RepoSettings{"acme/shop": {Setup: &formation.Setup{Run: []string{"make", "deps"}, Job: "build", When: []string{"create"}}}},
	}
	var asked []string
	name, g := lifecycle.SetupGuard(f, func(project, agent, repo string, run []string) (string, error) {
		asked = append(asked, agent+" "+repo+" "+strings.Join(run, " "))
		return "make deps ended 2", nil
	})
	if name != "setup" {
		t.Errorf("name %q", name)
	}
	if v := g.Check(t.Context(), contract.Start{Project: "acme", Agent: "builder-2"}); !v.Refused || !strings.Contains(v.Reason, "setup failed: make deps ended 2") {
		t.Errorf("builder-2: %+v", v)
	}
	if v := g.Check(t.Context(), contract.Start{Project: "acme", Agent: "scout"}); v.Refused {
		t.Errorf("scout, whose repo has no step: %+v", v)
	}
	if strings.Join(asked, "; ") != "builder-2 acme/shop make deps" {
		t.Errorf("asked %q", asked)
	}
}
