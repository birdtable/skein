package launchertest_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/claudebg"
	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/launcher/ssh"
	"github.com/birdtable/skein/internal/adapters/launcher/superset"
	"github.com/birdtable/skein/internal/adapters/launcher/tmux"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
	ws "github.com/birdtable/skein/internal/kernel/workspace"
)

// ownName is a launcher that makes the agent's folder and names it its own
// way, after its workspace's name, as Superset names a workspace.
type ownName struct{ *fake.Launcher }

func (o ownName) Provide(_ context.Context, w ws.Workspace) (ws.Provided, error) {
	return ws.Provided{Dir: filepath.Join(filepath.Dir(w.Dir), superset.WorkspaceName(w.Project, w.Agent)), Branch: w.Branch, Made: true}, nil
}

// TestProvideSame asks every launcher this build ships, and one that makes
// its own folder, for one workspace request through lifecycle.Provide, the
// one way a launcher's folder is asked for: each answers the folder and
// branch workspace.Resolve gives, a launcher that makes no folder with the
// worktree skein adds there, whatever seat or instance the request names.
// A launcher that names the folder its own way is refused, saying both.
//
// What it costs when this fails: tmux and Superset make one agent's folder
// in two places, and a resume, or a move from one launcher to the other,
// finds no folder and starts a new branch beside the agent's work.
func TestProvideSame(t *testing.T) {
	t.Parallel()
	agents := filepath.Join(string(filepath.Separator), "w", "acme", "agents")
	req := ws.Workspace{Project: "acme", Agent: "builder-2", Repo: "acme/shop", Main: "/w/acme/repos/acme/shop",
		Dir: ws.FolderOf(agents, "builder-2"), Seat: "acme-builder-2", Instance: "run-1"}
	want := ws.Resolve(req, agents)
	if want.Dir != filepath.Join(agents, "builder-2") || want.Branch != "skein/builder-2" {
		t.Fatalf("Resolve gives %s on %s, want %s/builder-2 on skein/builder-2", want.Dir, want.Branch, agents)
	}
	maker := fake.New()
	maker.Caps.Workspace = true
	ctx := context.Background()
	for _, l := range []spec.Launcher{&tmux.Launcher{Run: spec.Refuse}, &superset.Launcher{}, &claudebg.Launcher{}, &ssh.Launcher{}, maker} {
		got, err := lifecycle.Provide(ctx, l, req)
		if l.Capabilities().Workspace != (err == nil) || (err != nil && !errors.Is(err, spec.ErrNotSupported)) {
			t.Errorf("%s: %v, with Caps.Workspace %t", l.Name(), err, l.Capabilities().Workspace)
		}
		if got.Dir != want.Dir || got.Branch != want.Branch {
			t.Errorf("%s gives %s on %s, want %s on %s", l.Name(), got.Dir, got.Branch, want.Dir, want.Branch)
		}
	}
	own := ownName{fake.New()}
	own.Label, own.Caps.Workspace = "own", true
	_, err := lifecycle.Provide(ctx, own, req)
	if err == nil || !strings.Contains(err.Error(), "acme-builder-2 on skein/builder-2, not "+want.Dir) {
		t.Errorf("a launcher that names the folder its own way: %v, want it refused naming both", err)
	}
}
