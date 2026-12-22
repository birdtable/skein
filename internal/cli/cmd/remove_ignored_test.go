package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// remove names what git ignores in the worktree it removes, in its dry run
// and again before the removal; where that can't be read the worktree
// stays.
//
// What it costs when this fails: an .env or a built database goes with the
// worktree, and nothing said it would.
func TestRemoveNamesTheIgnoredFilesBeforeItDeletesThem(t *testing.T) { //nolint:paralleltest // serial: it swaps GitWrite and folderReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dir := p.worktree(t, "builder")
	swap(t, &folderReads, lifecycle.Reads(realIgnored{&there{}}))
	for name, body := range map[string]string{".git/info/exclude": "secret.env\nbuild/\n", "secret.env": "A=1\n", "build/a.out": "x\n", "build/b.out": "y\n"} {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const ran = "git worktree remove ran"
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{Run: func(context.Context, []string) ([]byte, error) {
		_, _ = os.Stdout.WriteString(ran + "\n") //nolint:forbidigo // marks in the captured output where the remove ran
		return nil, nil
	}}))
	remove := func() (string, int) {
		return capture(t, func() int { return Remove(RemoveOptions{File: p.file, Name: "builder"}) })
	}

	dryRun(t, true)
	out, code := remove()
	if code != 0 || strings.Contains(out, ran) {
		t.Fatalf("dry run: exit %d\n%s", code, out)
	}
	says(t, "dry run", out, "what git ignores there", "build/", "secret.env")

	dryRun(t, false)
	was := folderReads
	folderReads = unreadIgnored{was}
	roster, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	out, _ = remove()
	if strings.Contains(out, ran) {
		t.Fatalf("an unread list: the worktree was removed\n%s", out)
	}
	says(t, "an unread list", out, "ignored files could not be read")

	folderReads = was
	if err := os.WriteFile(p.file, roster, 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = remove()
	before, _, found := strings.Cut(out, ran)
	if code != 0 || !found {
		t.Fatalf("apply: exit %d\n%s", code, out)
	}
	says(t, "before the removal", before, "deleting with the worktree", "build/", "secret.env")
}

// unreadIgnored is folder reads whose ignored files can't be listed.
type unreadIgnored struct{ lifecycle.Reads }

func (unreadIgnored) Ignored(context.Context, string) ([]string, error) {
	return nil, errors.New("no git")
}

// realIgnored is the tests' folder reads with git's own list of ignored files.
type realIgnored struct{ lifecycle.Reads }

func (realIgnored) Ignored(ctx context.Context, dir string) ([]string, error) {
	return clones{}.Ignored(ctx, dir)
}
