package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A second WorktreeAdd of the same folder and branch changes nothing, and an
// ignored file .worktreeinclude names is copied once (#2395, G-315): the
// agent's commit, its edit of a copied file and the branch all stay as the
// agent left them, whichever launcher asks again.
//
// What it costs when this fails: a start that finds its folder already made
// is refused by git, or worse, makes the folder again and loses the agent's
// unpushed work.
func TestWorktreeAdd(t *testing.T) {
	t.Parallel()
	clone, _ := cloned(t)
	_ = os.WriteFile(filepath.Join(clone, ".gitignore"), []byte(".env\n"), 0o600)
	gitIn(t, clone, "add", ".gitignore")
	gitIn(t, clone, "commit", "-q", "-m", "ignore")
	_ = os.WriteFile(filepath.Join(clone, ".env"), []byte("A=1\n"), 0o600)
	ctx, dir := context.Background(), filepath.Join(isolate.TempDir(t), "agents", "b")
	w, base := Writer{}, workspace.Ref{Name: "main"}

	if err := w.WorktreeAdd(ctx, clone, dir, "skein/b", base, true); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Include(ctx, clone, dir, []string{".env"}); err != nil || strings.Join(got, " ") != ".env" {
		t.Fatalf("first copy: %q %v", got, err)
	}
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "the agent's work")
	work := gitIn(t, dir, "rev-parse", "HEAD")
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("A=2\n"), 0o600)

	for _, create := range []bool{true, false} {
		if err := w.WorktreeAdd(ctx, clone, dir, "skein/b", base, create); err != nil {
			t.Errorf("a second add (create=%v) of the same worktree: %v", create, err)
		}
	}
	if got, err := w.Include(ctx, clone, dir, []string{".env"}); err != nil || len(got) != 0 {
		t.Errorf("a second copy: %q %v", got, err)
	}
	if got := gitIn(t, dir, "rev-parse", "HEAD"); got != work {
		t.Errorf("the agent's commit is gone: HEAD %s, want %s", got, work)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".env")); string(b) != "A=2\n" {
		t.Errorf(".env is %q, the agent's edit was overwritten", b)
	}

	// The same folder asked for another branch is not the same worktree: git's refusal stands.
	if err := w.WorktreeAdd(ctx, clone, dir, "skein/other", base, true); err == nil {
		t.Error("another branch into a worktree that is there was added")
	}
}
