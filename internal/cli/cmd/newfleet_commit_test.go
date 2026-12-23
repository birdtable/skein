package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// copied is the roster of the fleet a setup is copied from.
const copied = "fleet = \"crew\"\nskein = \"0.6\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\nweb = { kind = \"builder\", repo = \"acme/shop\" }\n"

// The app's commit of a new fleet is made on main for the files setup wrote,
// and refused with its reason in an agent's session, off the main branch,
// beside something staged, in a merge, over a skein.toml git had, and once a
// file is no longer as setup wrote it. A copied setup's kinds go in by name, and
// a person's own file beside them stays out. A refusal commits nothing, and nothing is
// ever pushed.
//
// What it costs when this fails: skein commits on a branch it was not asked to,
// or takes a person's own work with it.
func TestTheAppCommitsOnlyWhatSetupWrote(t *testing.T) { //nolint:paralleltest // serial: it swaps GitWrite and sets SKEIN_AGENT
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{}))
	for name, c := range map[string]struct {
		before, after func(t *testing.T, g func(...string) string, dir string)
		agent, no     string
		from          string // the fleet copied
	}{
		"on main": {},
		"a copy": {from: "crew", before: func(t *testing.T, _ func(...string) string, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "kinds", "mine.md"), "mine\n")
		}},
		"a copy changed since": {from: "crew", after: func(t *testing.T, _ func(...string) string, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "kinds", "builder.md"), "mine\n")
		}, no: "kinds/builder.md is not as setup wrote it"},
		"agent":        {agent: "builder-2", no: "only a person commits from the app"},
		"other branch": {before: func(_ *testing.T, g func(...string) string, _ string) { g("checkout", "-q", "-b", "feature") }, no: "this repo is on feature, not main"},
		"staged": {before: func(t *testing.T, g func(...string) string, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "mine.go"), "package mine\n")
			g("add", "mine.go")
		}, no: "a file of yours is staged"},
		"merge": {before: func(t *testing.T, g func(...string) string, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, ".git", "MERGE_HEAD"), g("rev-parse", "HEAD")+"\n")
		}, no: "a merge is under way"},
		"rebase": {before: func(t *testing.T, _ func(...string) string, dir string) {
			t.Helper()
			if err := os.Mkdir(filepath.Join(dir, ".git", "rebase-merge"), 0o750); err != nil {
				t.Fatal(err)
			}
		}, no: "a rebase is under way"},
		"deleted by them": {before: func(t *testing.T, g func(...string) string, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "skein.toml"), "mine\n")
			g("add", "skein.toml")
			g("commit", "-q", "-m", "mine")
			if err := os.Remove(filepath.Join(dir, "skein.toml")); err != nil {
				t.Fatal(err)
			}
		}, no: "git had one of these files before setup"},
		"changed since": {after: func(t *testing.T, _ func(...string) string, dir string) {
			t.Helper()
			writeFile(t, filepath.Join(dir, "skein.toml"), "mine\n")
		}, no: "skein.toml is not as setup wrote it"},
	} {
		t.Run(name, func(t *testing.T) { //nolint:paralleltest // serial: as its parent
			t.Setenv("SKEIN_AGENT", c.agent)
			root := isolate.TempDir(t)
			dir, origin := filepath.Join(root, "acme"), filepath.Join(root, "origin.git")
			git := func(in string) func(...string) string {
				return func(args ...string) string {
					t.Helper()
					run := exec.Command("git", append([]string{"-C", in}, args...)...) //nolint:noctx // a test's own repository
					run.Env = testkit.Clean(os.Environ())
					out, err := run.CombinedOutput()
					if err != nil {
						t.Fatalf("git %v: %v\n%s", args, err, out)
					}
					return strings.TrimSpace(string(out))
				}
			}
			git(root)("init", "-q", "--bare", "-b", "main", origin)
			git(root)("init", "-q", "-b", "main", dir)
			g := git(dir)
			g("config", "user.name", "Ada")
			g("config", "user.email", "ada@example.com")
			writeFile(t, filepath.Join(dir, "main.go"), "package main\n")
			g("add", ".")
			g("commit", "-q", "-m", "start")
			g("remote", "add", "origin", origin)
			g("push", "-q", "origin", "main")
			if c.before != nil {
				c.before(t, g, dir)
			}
			head, pushed := g("rev-parse", "HEAD"), git(origin)("for-each-ref")
			mk := initfleet.Maker{Home: root, RepoAt: repoAt, Commits: commitsHere(), RosterOf: func(string) (string, error) { return filepath.Join(root, "crew", "skein.toml"), nil }}
			ask, want, left := initfleet.Ask{Dir: dir}, []string{"skein.toml"}, ""
			if c.from != "" {
				ask.Setup, ask.From = 2, c.from
				crew := filepath.Join(root, "crew")
				writeFile(t, filepath.Join(crew, "skein.toml"), copied)
				writeFile(t, filepath.Join(crew, "kinds", "builder.md"), "Build.\n")
				want, left = []string{"kinds/builder.md", "skein.toml"}, "?? kinds/mine.md"
			}
			made, err := mk.Apply(context.Background(), ask)
			if err != nil {
				t.Fatal(err)
			}
			if c.after != nil {
				c.after(t, g, dir)
			} else if (made.No == "") != (c.no == "") || !strings.Contains(made.No, c.no) {
				t.Errorf("setup leaves it as %q, not %q", made.No, c.no)
			}
			err = mk.Commit(context.Background(), made)
			if got := git(origin)("for-each-ref"); got != pushed {
				t.Errorf("origin moved to %q", got)
			}
			if c.no != "" {
				if err == nil || !strings.Contains(err.Error(), c.no) || g("rev-parse", "HEAD") != head {
					t.Errorf("the commit is refused with %v, not %q", err, c.no)
				}
				return
			}
			files := strings.Fields(g("show", "--format=", "--name-only", "HEAD"))
			if err != nil || len(files) < 2 || !strings.HasPrefix(files[0], "docs/runs/") || !slices.Equal(files[1:], want) || g("status", "--porcelain") != left {
				t.Errorf("it committed %q, %v, and left %q", files, err, g("status", "--porcelain"))
			}
		})
	}
}
