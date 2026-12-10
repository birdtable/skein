package lifecycle_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
	ws "github.com/birdtable/skein/internal/kernel/workspace"
)

// A folder is the agent's launcher's to make only where its Caps say so:
// through a Mux, the agent's launcher is asked, and one without
// Caps.Workspace answers ErrNotSupported, so skein adds a git worktree.
//
// What it costs when this fails: tmux is asked for a folder it can't make
// and the start fails, or Superset's agent gets a git worktree beside the
// workspace Superset makes.
func TestOnlyALauncherWithTheCapabilityMakesTheFolder(t *testing.T) {
	t.Parallel()
	plain, maker := fakelauncher.New(), fakelauncher.New()
	plain.Label, maker.Label = "plain", "maker"
	maker.Caps.Workspace = true
	m := &lifecycle.Mux{Default: "plain", By: map[string]spec.Launcher{"plain": plain, "maker": maker}, Pick: func(a string) string {
		if a == "builder-2" {
			return "maker"
		}
		return ""
	}}
	ctx := context.Background()
	if _, err := lifecycle.Provide(ctx, m, ws.Workspace{Agent: "builder-1", Dir: "/d1"}); !errors.Is(err, spec.ErrNotSupported) {
		t.Errorf("a launcher without the capability: %v", err)
	}
	p, err := lifecycle.Provide(ctx, m, ws.Workspace{Agent: "builder-2", Dir: "/d2"})
	if err != nil || p.Dir != "/d2" || !p.Made {
		t.Errorf("the agent's launcher with it: %+v %v", p, err)
	}
	if len(plain.Calls) != 0 || strings.Join(maker.Calls, ",") != "provide builder-2" {
		t.Errorf("calls: plain %v, maker %v", plain.Calls, maker.Calls)
	}
	if _, err := lifecycle.Provide(ctx, &tmux.Launcher{Run: spec.Refuse}, ws.Workspace{Agent: "hub"}); !errors.Is(err, spec.ErrNotSupported) {
		t.Errorf("tmux: %v", err)
	}
}
