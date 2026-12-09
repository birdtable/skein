package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A clean worktree is taken away, its folder and git's record of it; one
// with an untracked file is refused by git's own check and stays, the file
// in it; and the main clone itself is refused.
//
// What it costs when this fails: a remove deletes an agent's work that was
// never committed, or the main clone every agent's folder hangs off.
func TestAWorktreeRemoveTakesACleanTreeAndKeepsADirtyOne(t *testing.T) {
	t.Parallel()
	clone, at := cloned(t)
	ctx, w := context.Background(), Writer{}
	agents := filepath.Join(isolate.TempDir(t), "agents")
	clean, dirty := filepath.Join(agents, "clean"), filepath.Join(agents, "dirty")
	for _, d := range []string{clean, dirty} {
		if err := w.WorktreeAdd(ctx, clone, d, "skein/"+filepath.Base(d), workspace.Ref{Name: "origin/main", Commit: at}, true); err != nil {
			t.Fatalf("add %s: %v", d, err)
		}
	}
	unsaved := filepath.Join(dirty, "notes.txt")
	if err := os.WriteFile(unsaved, []byte("not committed\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := w.WorktreeRemove(ctx, clone, clean); err != nil {
		t.Fatalf("remove the clean worktree: %v", err)
	}
	if exists(clean) || strings.Contains(gitIn(t, clone, "worktree", "list"), clean) {
		t.Errorf("the clean worktree %s is still there, or git still lists it", clean)
	}
	if err := w.WorktreeRemove(ctx, clone, dirty); err == nil || !strings.Contains(err.Error(), "git worktree remove") {
		t.Errorf("the worktree with an untracked file: %v, want git's refusal", err)
	}
	if !exists(unsaved) {
		t.Errorf("the untracked file %s is gone", unsaved)
	}
	if err := w.WorktreeRemove(ctx, clone, clone); err == nil || !exists(filepath.Join(clone, "a.txt")) {
		t.Errorf("the main clone: %v, want it refused and left whole", err)
	}
}

// The command line is git worktree remove, the folder after --, never
// --force, and a folder that reads as an option is refused before anything
// runs.
//
// What it costs when this fails: a remove is forced past git's own check,
// or a folder's name is read as a flag.
func TestTheRemoveCommandLineIsNeverForced(t *testing.T) {
	t.Parallel()
	var got []string
	w := Writer{Run: func(_ context.Context, argv []string) ([]byte, error) { got = argv; return nil, nil }}
	if err := w.WorktreeRemove(context.Background(), "/m", "/m/agents/b"); err != nil {
		t.Fatal(err)
	}
	want := append(hooksOff(), "-C", "/m", "worktree", "remove", "--", "/m/agents/b")
	if !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	for _, bad := range [][2]string{{"-f", "/m/agents/b"}, {"/m", "--force"}, {"", "/m/agents/b"}, {"/m", ""}} {
		got = nil
		if err := w.WorktreeRemove(context.Background(), bad[0], bad[1]); err == nil || got != nil {
			t.Errorf("remove %q from %q: %v, ran %q, want it refused with nothing run", bad[1], bad[0], err, got)
		}
	}
}
