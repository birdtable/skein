package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// startsAfterListing is the fake launcher where another process, the
// Engine's round, starts an agent just after a read has listed what the
// launcher holds: started runs once, between that list and Claude's.
type startsAfterListing struct {
	*fakelauncher.Launcher
	started func()
}

func (l *startsAfterListing) ran() {
	if f := l.started; f != nil {
		l.started = nil
		f()
	}
}

func (l *startsAfterListing) ListAll(ctx context.Context) ([]spec.Labelled, error) {
	defer l.ran()
	return l.Launcher.ListAll(ctx)
}

func (l *startsAfterListing) List(ctx context.Context, project string) ([]spec.Handle, error) {
	defer l.ran()
	return l.Launcher.List(ctx, project)
}

// An agent that comes up between a read's list of the launcher's sessions and
// its list of Claude's is in the second alone, so the launcher is asked once
// more: that reading has it as the launcher's own, counted once, and starts
// nothing beside it. One the launcher does not hold then either is somebody
// else's. Once it goes down it is started again, by a fleet start and by a
// round that kept the first reading.
//
// What it costs when this fails: an agent skein started is said to be
// another's (B-736), or stays down when its session ends.
func TestAnAgentThatComesUpBetweenTheTwoReadsIsStartedAgainWhenItFalls(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	p := newProject(t, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/acme\" }\n")
	p.worktree(t, "builder")
	between := &startsAfterListing{Launcher: p.fake}
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return between, nil })
	comesUp := func() {
		p.fake.Hold("acme", "builder")
		p.session(t, map[string]string{"builder": "idle"})
	}
	falls := func() {
		p.fake.ServerGone()
		if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	up := func(dry bool) string {
		t.Helper()
		dryRun(t, dry)
		out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
		if code != 0 {
			t.Errorf("fleet start, dry %t: exit %d\n%s", dry, code, out)
		}
		return out
	}
	const outside = "outside skein's launcher"

	for _, dry := range []bool{true, false} {
		between.started = comesUp
		if out := up(dry); strings.Contains(out, outside) || len(p.starts()) != 0 {
			t.Errorf("dry %t, come up between the reads: started %v\n%s", dry, p.starts(), out)
		}
		between.started = nil
		falls()
		between.started = func() { p.session(t, map[string]string{"builder": "idle"}) }
		if out := up(dry); !strings.Contains(out, outside) || len(p.starts()) != 0 {
			t.Errorf("dry %t, a session no launcher holds: started %v\n%s", dry, p.starts(), out)
		}
		falls()
	}
	if out := up(false); len(p.starts()) != 1 {
		t.Errorf("fallen since: started %v, want builder\n%s", p.starts(), out)
	}

	falls()
	between.started = comesUp
	was := wholeRead(t, p)
	if o, n := was.World.Observed["builder"], was.World.Fleet; !o.Held || !o.State.Running() || n.Running != 1 || n.Machine != 1 || n.ByKind["builder"] != 1 {
		t.Fatalf("the round's reading does not have it as the launcher's, once: %+v, counted %+v", o, n)
	}
	falls()
	_, made, release, ok := planAgents(t.Context(), was, []string{"builder"}, noTurn)
	if !ok {
		t.Fatal("the round read the whole fleet")
	}
	defer release()
	if a, found := actionFor(made, "builder"); !found || !a.Starts() {
		t.Errorf("a round that kept the first reading leaves builder down: %+v", plan.Plan{Actions: made.Actions})
	}
}
