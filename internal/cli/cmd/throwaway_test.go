package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// A throwaway starts in a folder of its own, under the project's agents
// folder, and never in the folder the roster lives in.
//
// What it costs when this fails: a reviewer started with skein agent run works in
// the operator's clone of the roster, beside whatever the operator has open
// there, and its stop is refused over files it never touched.
func TestAThrowawayStartsInAFolderOfItsOwn(t *testing.T) {
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
hub = { kind = "lead", repo = "me/acme" }
`)
	_ = os.WriteFile(filepath.Join(filepath.Dir(p.file), "kinds-scout.toml"), nil, 0o600)
	p.fake.Hold("acme", "hub")
	p.worktree(t, "hub")
	p.session(t, map[string]string{"hub": "idle"})
	t.Setenv("SKEIN_AGENT", "hub")
	dryRun(t, false)
	out, code := capture(t, func() int { return Run(t.Context(), RunOptions{File: p.file, Kind: "builder", Task: "list callers"}) })
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	s := p.starts()
	if len(s) != 1 {
		t.Fatalf("%v", s)
	}
	got := p.fake.Started[s[0]].Dir
	if want := filepath.Join(p.home, "agents", s[0]); got != want {
		t.Errorf("the throwaway started in %s, want its own folder %s (the roster's is %s)", got, want, filepath.Dir(p.file))
	}
	if st, err := os.Stat(got); err != nil || !st.IsDir() {
		t.Errorf("its folder was not made: %v", err)
	}
}

// A throwaway's stop reads its own folder, which no git holds, as nothing
// unsaved; a folder git holds still counts what is in it.
//
// What it costs when this fails: a throwaway can never be stopped, since its
// folder is no repository and an unread tree is refused (R3).
func TestAThrowawaysFolderHoldsNothingToSave(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scratch := t.TempDir()
	if why := stopUnsaved(ctx, scratch, true); why != "" {
		t.Errorf("a made folder in no repository: %q", why)
	}
	if why := stopUnsaved(ctx, scratch, false); why == "" {
		t.Error("an agent's own folder that git cannot read was called clean")
	}
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "a"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if why := stopUnsaved(ctx, repo, true); !strings.Contains(why, "1 file is changed") {
		t.Errorf("a throwaway in a repository with a new file: %q", why)
	}
	_ = ending.Code(ending.Failed)
}

// stopUnsaved is lifecycle.Unsaved's words for dir, read as a stop reads it.
func stopUnsaved(ctx context.Context, dir string, made bool) string {
	why, _ := lifecycle.Unsaved(ctx, dir, made, gitRead)
	return why
}
