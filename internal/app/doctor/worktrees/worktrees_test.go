package worktrees

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/doctor/location"
)

// osDisk reads the test's temp folders as the disk adapter reads a worktree.
type osDisk struct{}

func (osDisk) ReadDir(dir string) ([]fs.DirEntry, error) { return os.ReadDir(dir) }
func (osDisk) Readlink(path string) (string, error)      { return os.Readlink(path) }

// #1831, 11.5, wired by #909. An agent's worktree holding a link to skein's
// folder is a warning naming the link and the rm that removes it, through
// the roster's own rule; an agent whose folder is not there yet adds nothing,
// and neither does a clean worktree.
//
// What it costs when this fails: the walk that landed unwired stays unwired,
// and an agent whose worktree links to machine.toml's folder is never told.
func TestAWorktreeLinkToTheSkeinFolderIsAWarningWithItsFix(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	skein := filepath.Join(root, "config", "skein")
	grown, clean := filepath.Join(root, "agents", "builder"), filepath.Join(root, "agents", "builder-2")
	for _, d := range []string{skein, grown, filepath.Join(clean, "src")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(skein, filepath.Join(grown, "sk")); err != nil {
		t.Fatal(err)
	}
	protected := []location.Protected{{Name: "the skein folder", Path: skein}}
	agents := []location.Agent{{Name: "builder", Worktree: grown}, {Name: "builder-2", Worktree: clean}, {Name: "builder-3", Worktree: filepath.Join(root, "agents", "builder-3")}}
	w, u := Read(osDisk{}, agents, protected)
	if len(w) != 1 || !strings.Contains(w[0], "builder's worktree holds a link that reaches the skein folder") || !strings.Contains(w[0], "; remove the link: rm "+filepath.Join(grown, "sk")) || len(u) != 0 {
		t.Errorf("warnings %q, unread %q", w, u)
	}
	if w, u := Read(osDisk{}, agents[1:], protected); len(w) != 0 || len(u) != 0 {
		t.Errorf("a clean worktree and one not there: warnings %q, unread %q", w, u)
	}
	if got := Protected("", ""); len(got) != 0 {
		t.Errorf("no folder known protects nothing: %v", got)
	}
	if got := Protected(skein, "/p"); len(got) != 2 || got[1].Path != filepath.Join("/p", "hooks") {
		t.Errorf("the skein folder and the plugin's hooks: %v", got)
	}
}
