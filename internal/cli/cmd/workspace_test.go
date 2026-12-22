package cmd

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

const threeBuilders = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 3

[agents]
builder-1 = { kind = "builder", repo = "me/acme" }
builder-2 = { kind = "builder", repo = "me/acme" }
builder-3 = { kind = "builder", repo = "me/acme" }
`

// there is a machine where every agent's folder is there already: the
// tests of everything but the folder.
type there struct{ origin }

func (*there) Included(context.Context, string) ([]string, error) { return nil, nil }

func (*there) Look(main, _ string) (lifecycle.Found, error) {
	if main == "" {
		return lifecycle.Clone, nil
	}
	return lifecycle.WorktreeOfMain, nil
}

// origin is a main clone as the reads see it, and git's side of each add:
// a folder whose .git names the clone, as a linked worktree's does. It runs
// no git (#178): the git adapter's own test runs it.
type origin struct {
	main, at string
	incl     []string
	added    []lifecycle.Worktree
	argv     [][]string
}

func (o *origin) Look(main, dir string) (lifecycle.Found, error) { return clones{}.Look(main, dir) }

func (o *origin) FetchIfOld(context.Context, string, time.Duration, time.Time) (time.Time, error) {
	return time.Time{}, nil
}

func (o *origin) Branch(context.Context, string, string) (string, string, error) { return "", "", nil }

func (o *origin) Default(context.Context, string) (workspace.Ref, error) {
	return workspace.Ref{Name: "origin/main", Commit: o.at}, nil
}

func (o *origin) Worktrees(context.Context, string) ([]lifecycle.Worktree, error) {
	out := []lifecycle.Worktree{{Dir: o.main, Branch: "main"}}
	for _, w := range o.added {
		out = append(out, lifecycle.Worktree{Dir: w.Dir, Branch: w.Branch})
	}
	return out, nil
}

func (o *origin) Included(context.Context, string) ([]string, error) { return o.incl, nil }

func (o *origin) Ignored(context.Context, string) ([]string, error) { return nil, nil }

func (o *origin) Absent(dir string, files []string) []string { return clones{}.Absent(dir, files) }

// run is git's clone and worktree add, for the argv CloneArgv and AddArgv
// build.
func (o *origin) run(t *testing.T) workspace.Runner {
	return func(_ context.Context, argv []string) ([]byte, error) {
		o.argv = append(o.argv, argv)
		if slices.Contains(argv, "clone") {
			return nil, os.MkdirAll(filepath.Join(argv[len(argv)-1], ".git"), 0o700)
		}
		i := slices.Index(argv, "-b")
		branch, dir := argv[i+1], argv[i+2]
		meta := filepath.Join(o.main, ".git", "worktrees", filepath.Base(dir))
		if err := os.MkdirAll(meta, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		o.added = append(o.added, lifecycle.Worktree{Dir: dir, Branch: branch})
		return nil, os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+filepath.ToSlash(meta)+"\n"), 0o600)
	}
}

// mainClone is p's main clone of me/acme, with origin/main at a commit.
func (p *project) mainClone(t *testing.T) *origin {
	t.Helper()
	o := p.origin(t)
	if err := os.MkdirAll(filepath.Join(o.main, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	return o
}

// origin is me/acme on origin, with no main clone yet.
func (p *project) origin(t *testing.T) *origin {
	t.Helper()
	o := &origin{main: filepath.Join(p.home, "repos", "me", "acme"), at: "3f2a9c1d0b7e6a5f4c3b2a1908f7e6d5c4b3a291"}
	swap(t, &folderReads, lifecycle.Reads(o))
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{Run: o.run(t)}))
	return o
}

// files is every path under the dirs and what it holds, to say a run wrote
// nothing.
func files(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, d := range dirs {
		_ = filepath.WalkDir(d, func(path string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				b, _ := os.ReadFile(path) //nolint:gosec // the test's own folders
				out[path] = string(b)
			} else if err == nil {
				out[path] = "/"
			}
			return nil
		})
	}
	return out
}

// Folders made by the start (#561): a roster with three agents on one
// repo and no folders runs at once. The dry run names each worktree, the
// commit it starts from, and writes nothing. up --apply adds two worktrees
// on two branches and starts both, and the third agent's folder, there and
// not a checkout, blocks its start and is left as it was. A second up
// --apply adds nothing (the control).
//
// What it costs when this fails: a second agent on a repo waits for a person
// to type a git line, or skein writes into a folder it does not own.
func TestUpMakesEachAgentsWorktreeOnceAndRefusesAFolderItDoesNotOwn(t *testing.T) {
	p := newProject(t, threeBuilders)
	o := p.mainClone(t)
	agents := filepath.Join(p.home, "agents")
	theirs := filepath.Join(agents, "builder-3")
	if err := os.MkdirAll(theirs, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(theirs, "notes.txt"), []byte("mine\n"), 0o600)
	o.incl = []string{".env"}
	_ = os.WriteFile(filepath.Join(o.main, ".env"), []byte("A=1\n"), 0o600)
	roots := []string{filepath.Dir(p.file), os.Getenv("XDG_STATE_HOME"), os.Getenv("XDG_DATA_HOME"), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("LOCALAPPDATA")}
	before := files(t, roots...)

	dryRun(t, true)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	flat := strings.Join(strings.Fields(out), " ")
	for _, n := range []string{"1", "2"} {
		if want := "would add worktree " + filepath.Join("agents", "builder-"+n) + " on skein/builder-" + n + " from origin/main 3f2a9c1"; !strings.Contains(flat, want) {
			t.Fatalf("dry run: exit %d, want %q\n%s", code, want, out)
		}
	}
	if !strings.Contains(flat, "would include 1 ignored file into "+filepath.Join("agents", "builder-1")+" (.env)") {
		t.Errorf("the dry run names no ignored file:\n%s", out)
	}
	if !strings.Contains(flat, filepath.Join("agents", "builder-3")+" exists and is not a worktree of "+o.main+": nothing written") {
		t.Errorf("the folder skein does not own does not block its start by name:\n%s", out)
	}
	if len(o.argv) != 0 || len(p.starts()) != 0 {
		t.Fatalf("a dry run ran %v or started %v", o.argv, p.starts())
	}
	if after := files(t, roots...); !maps.Equal(before, after) {
		t.Fatalf("a dry run wrote:\n%v\n%v", before, after)
	}

	con.SetDryRun(false)
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if strings.Join(p.starts(), " ") != "builder-1 builder-2" {
		t.Fatalf("apply started %v\n%s", p.starts(), out)
	}
	if len(o.added) != 2 || o.added[0].Branch != "skein/builder-1" || o.added[1].Branch != "skein/builder-2" {
		t.Errorf("the worktrees added: %+v", o.added)
	}
	for _, argv := range o.argv {
		if strings.Join(argv[len(argv)-1:], "") != "origin/main" || !slices.Contains(argv, "--no-track") {
			t.Errorf("a new branch is not made at origin/main, tracking nothing: %q", argv)
		}
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "worktree builder-1: "+filepath.Join("agents", "builder-1")+" on skein/builder-1 from origin/main 3f2a9c1") ||
		!strings.Contains(got, "included builder-1: .env into "+filepath.Join(agents, "builder-1")) {
		t.Errorf("the ledger has no line for the worktree added or its file:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(agents, "builder-2", ".env")); string(b) != "A=1\n" { //nolint:gosec // the test's own file
		t.Error("builder-2's .env was not copied")
	}
	if b, _ := os.ReadFile(filepath.Join(theirs, "notes.txt")); string(b) != "mine\n" || exists(filepath.Join(theirs, ".git")) { //nolint:gosec // the test's own file
		t.Error("the blocked folder was written into")
	}

	p.session(t, map[string]string{"builder-1": "idle", "builder-2": "idle"})
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if strings.Contains(out, "add worktree") || strings.Contains(out, "include") || len(o.argv) != 2 || len(p.starts()) != 2 {
		t.Errorf("a second up added %d or started %v\n%s", len(o.argv), p.starts(), out)
	}
}

// Clones made by the start (#570): with no main clone, the plan clones
// the repo once, ahead of the first start that needs it, with an add_dirs
// repo's clone beside it, and adds each worktree after; the dry run writes
// nothing. The apply clones, then decides each folder again from the clone
// and adds it, and starts both. A second up clones nothing (the control).
//
// What it costs when this fails: a person types a clone for every repo
// before a roster runs, or skein clones a repo twice into one folder.
func TestUpClonesAMissingRepoOnceThenAddsEachWorktree(t *testing.T) {
	p := newProject(t, strings.Replace(threeBuilders, `builder-3 = { kind = "builder", repo = "me/acme" }`+"\n", "", 1))
	o := p.origin(t)
	_ = os.MkdirAll(filepath.Join(filepath.Dir(p.file), "agents"), 0o700)
	_ = os.WriteFile(filepath.Join(filepath.Dir(p.file), "agents", "builder-1.toml"), []byte("add_dirs = [\"repos/me/docs\"]\n"), 0o600)
	roots := []string{filepath.Dir(p.file), os.Getenv("XDG_STATE_HOME"), os.Getenv("XDG_DATA_HOME"), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("LOCALAPPDATA")}
	before := files(t, roots...)

	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	flat := strings.Join(strings.Fields(out), " ")
	for _, want := range []string{
		"would clone me/acme into " + filepath.Join("repos", "me", "acme") + " from https://github.com/me/acme, with the machine's git login",
		"would clone me/docs into " + filepath.Join("repos", "me", "docs") + " from https://github.com/me/docs, with the machine's git login",
		"would add worktree " + filepath.Join("agents", "builder-1") + " on skein/builder-1, from what origin has once cloned",
		"would add worktree " + filepath.Join("agents", "builder-2") + " on skein/builder-2, from what origin has once cloned",
	} {
		if strings.Count(flat, want) != 1 {
			t.Errorf("the dry run says %q %d times\n%s", want, strings.Count(flat, want), out)
		}
	}
	if len(o.argv) != 0 || len(p.starts()) != 0 || !maps.Equal(before, files(t, roots...)) {
		t.Fatalf("a dry run ran %v, started %v or wrote", o.argv, p.starts())
	}

	con.SetDryRun(false)
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	var ran []string
	for _, argv := range o.argv {
		verb := "worktree"
		if slices.Contains(argv, "clone") {
			verb = "clone"
		}
		ran = append(ran, verb+" "+argv[len(argv)-1])
	}
	want := []string{"clone " + o.main, "clone " + filepath.Join(p.home, "repos", "me", "docs"), "worktree origin/main", "worktree origin/main"}
	if !slices.Equal(ran, want) || strings.Join(p.starts(), " ") != "builder-1 builder-2" {
		t.Fatalf("apply ran %q, started %v\n%s", ran, p.starts(), out)
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "cloned builder-1: me/acme into "+filepath.Join("repos", "me", "acme")+" from https://github.com/me/acme") {
		t.Errorf("the ledger has no line for the clone:\n%s", got)
	}

	p.session(t, map[string]string{"builder-1": "idle", "builder-2": "idle"})
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if strings.Contains(out, "clone") || strings.Contains(out, "add worktree") || len(o.argv) != 4 {
		t.Errorf("a second up cloned or added %d\n%s", len(o.argv)-4, out)
	}
}
