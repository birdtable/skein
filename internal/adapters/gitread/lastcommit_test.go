package gitread

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// rosterRepo is a repository whose roster, under sub ("" for its top),
// was last changed by the commit it answers, with a later commit that
// changed only a run log beside it.
func rosterRepo(t *testing.T, sub string) (repo, roster, commit string) {
	t.Helper()
	repo = isolate.TempDir(t)
	roster = filepath.Join(repo, sub)
	gitIn(t, repo, "init", "-q", "-b", "main")
	for _, name := range []string{"skein.toml", "skein.md", "kinds/builder.toml", "agents/hub.toml"} {
		writeIn(t, roster, name)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "the roster")
	commit = gitIn(t, repo, "rev-parse", "HEAD")
	writeIn(t, repo, "docs/runs/2026-12-06.md")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "a run log line")
	return repo, roster, commit
}

// A clean roster names the last commit that changed one of its files, not
// HEAD's when HEAD changed something else; a file changed, staged or new
// among them is not clean, and a dirty file elsewhere leaves it clean. A
// path that climbs out of the folder is refused before git runs.
//
// What it costs when this fails: a configuration version names a commit
// that does not hold what the start read, and the reviewed-change check
// (#1983) passes a roster edit no one approved, or blames a run log line.
func TestLastCommitNamesTheRostersCommitAndSaysWhenItIsNotWhatIsOnDisk(t *testing.T) {
	t.Parallel()
	if noGit(t) {
		return
	}
	ctx := context.Background()
	rosterFiles := []string{"skein.toml", "skein.md", "kinds", "agents"}
	for _, sub := range []string{"", "roster"} {
		repo, roster, want := rosterRepo(t, sub)
		c, err := LastCommit(ctx, roster, rosterFiles)
		if err != nil || c.SHA != want || c.Clean != spec.Yes {
			t.Fatalf("roster at %q: %+v, %v; want %s, clean", sub, c, err, want)
		}

		writeIn(t, repo, "notes.txt")
		if c, err := LastCommit(ctx, roster, rosterFiles); err != nil || c.SHA != want || c.Clean != spec.Yes {
			t.Errorf("roster at %q, a file outside it new: %+v, %v; want %s, clean", sub, c, err, want)
		}

		for _, dirty := range []struct {
			name string
			make func()
		}{
			{"a changed card", func() { appendTo(t, filepath.Join(roster, "kinds", "builder.toml")) }},
			{"a staged roster", func() {
				appendTo(t, filepath.Join(roster, "skein.toml"))
				gitIn(t, repo, "add", "-A")
			}},
			{"a new agent file", func() { writeIn(t, roster, "agents/builder-2.toml") }},
		} {
			gitIn(t, repo, "reset", "-q", "--hard")
			gitIn(t, repo, "clean", "-q", "-fd", "--", roster)
			dirty.make()
			c, err := LastCommit(ctx, roster, rosterFiles)
			if err != nil || c.SHA != want || c.Clean != spec.No {
				t.Errorf("roster at %q, %s: %+v, %v; want %s, not clean", sub, dirty.name, c, err, want)
			}
		}
	}

	_, roster, _ := rosterRepo(t, "")
	if c, err := LastCommit(ctx, roster, []string{"../elsewhere"}); err == nil {
		t.Errorf("a path out of the roster's folder read %+v", c)
	}
	if c, err := LastCommit(ctx, roster, []string{"never-committed.toml"}); err == nil || c.SHA != "" {
		t.Errorf("a path no commit changed: %+v, %v; want an error and no commit", c, err)
	}
}

// appendTo adds a line to the file at p.
func appendTo(t *testing.T, p string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString("changed\n"); err != nil {
		t.Fatal(err)
	}
}
