package prune

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var now = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// fakeGit answers Status for the repos it names, and a clean tree for any
// other; unread names a repo whose status can't be read.
type fakeGit struct {
	spec.Git
	dirty, unpushed map[string]int
	unread          map[string]bool
}

func (g fakeGit) Status(_ context.Context, dir string) (spec.Worktree, error) {
	if g.unread[filepath.Base(dir)] {
		return spec.Worktree{}, errors.New("git status: exit status 128")
	}
	d, u := g.dirty[filepath.Base(dir)], g.unpushed[filepath.Base(dir)]
	return spec.Worktree{Dirty: &d, Unpushed: &u}, nil
}

// write makes path with body, touched at.
func write(t *testing.T, path, body string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	touch(t, path, at)
}

func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// repo makes a folder that holds a git repository at path.
func repo(t *testing.T, path string, at time.Time) {
	t.Helper()
	write(t, filepath.Join(path, ".git", "HEAD"), "ref: refs/heads/main\n", at)
	write(t, filepath.Join(path, "main.go"), "package main\n", at)
	for _, d := range []string{filepath.Join(path, ".git"), path} {
		touch(t, d, at)
	}
}

// fixture is an agents folder of a roster of builder and hub, and of gone,
// an orphan: old, recent, dirty and unpushed scratch, and what it holds.
func fixture(t *testing.T) string {
	t.Helper()
	agents := filepath.Join(t.TempDir(), "acme", "agents")
	old, recent := now.Add(-10*24*time.Hour), now.Add(-time.Hour)
	s := filepath.Join(agents, "builder", "scratch")
	write(t, filepath.Join(s, "old-notes.md"), "notes", old)
	write(t, filepath.Join(s, "recent.md"), "draft", recent)
	repo(t, filepath.Join(s, "pr-12"), old) // old and clean: goes
	repo(t, filepath.Join(s, "pr-13"), old) // old and dirty: stays
	repo(t, filepath.Join(s, "pr-14"), old) // old and unpushed: stays
	repo(t, filepath.Join(s, "pr-15"), old) // old and unread: stays
	write(t, filepath.Join(agents, "builder", "session.json"), "{}", old)
	write(t, filepath.Join(agents, "hub", "scratch", "old.log"), "log", old)
	g := filepath.Join(agents, "gone")
	write(t, filepath.Join(g, "session.json"), "{}", recent)
	mod := filepath.Join(g, "scratch", "gopath", "pkg", "mod", "example.com", "m@v1.0.0")
	write(t, filepath.Join(mod, "go.mod"), "module example.com/m\n", old)
	for _, d := range []string{mod, filepath.Dir(mod)} {
		if err := os.Chmod(d, 0o555); err != nil { // as Go's module cache leaves them
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = filepath.Walk(agents, func(p string, _ os.FileInfo, _ error) error { return os.Chmod(p, 0o700) })
	})
	return agents
}

func options(agents string) Options {
	return Options{
		Agents: agents, Named: func(n string) bool { return n == "builder" || n == "hub" },
		Live:  func(_ context.Context, n string) (bool, string) { return n == "hub", "" },
		Git:   fakeGit{dirty: map[string]int{"pr-13": 2}, unpushed: map[string]int{"pr-14": 1}, unread: map[string]bool{"pr-15": true}},
		After: 7 * 24 * time.Hour, Now: now,
	}
}

func byPath(agents string, items []Item) map[string]Item {
	out := map[string]Item{}
	for _, it := range items {
		rel, _ := filepath.Rel(agents, it.Path)
		out[rel] = it
	}
	return out
}

// #3475's prune: a roster agent's scratch untouched for After goes, and
// what is recent, holds a commit or a change no remote has, or can't be
// read stays, each with why; a live agent's folder stays whole (R3); an
// orphan, a folder no roster names, goes whole, its read-only module files
// made writable first. It fails against a prune that weighs age alone.
func TestPruneKeepsWorkAndNamesWhy(t *testing.T) {
	agents := fixture(t)
	o := options(agents)
	items, err := Plan(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	got := byPath(agents, items)
	for rel, want := range map[string]string{
		"builder/scratch/old-notes.md": "delete: untouched for 10 days",
		"builder/scratch/pr-12":        "delete: untouched for 10 days",
		"builder/scratch/recent.md":    "keep: touched 1 hour ago, under the 7 days",
		"builder/scratch/pr-13":        "keep: pr-13 has 2 paths not committed",
		"builder/scratch/pr-14":        "keep: pr-14 has 1 commit no remote holds",
		"builder/scratch/pr-15":        "keep: pr-15's git status could not be read: git status: exit status 128",
		"hub":                          "keep: hub runs now, and a live agent's folder is its own (R3)",
		"gone":                         "delete: no roster names gone",
	} {
		it, ok := got[rel]
		verb := "keep"
		if it.Delete {
			verb = "delete"
		}
		if !ok || !strings.HasPrefix(verb+": "+it.Why, want) {
			t.Errorf("%s: %s: %q, want %q", rel, verb, it.Why, want)
		}
	}
	if _, ok := got["builder/session.json"]; ok {
		t.Error("a roster agent's binding is listed: only its scratch is pruned")
	}
	if g := got["gone"]; g.Bytes == 0 || !g.Orphan || !g.Touched.Equal(now.Add(-time.Hour)) {
		t.Errorf("an orphan says its size and when it was last touched: %+v", g)
	}

	if errs := Apply(items); len(errs) > 0 {
		t.Fatal(errs)
	}
	var left []string
	_ = filepath.Walk(agents, func(p string, _ os.FileInfo, _ error) error {
		if rel, _ := filepath.Rel(agents, p); strings.Count(rel, string(filepath.Separator)) <= 2 && rel != "." {
			left = append(left, rel)
		}
		return nil
	})
	for _, rel := range []string{"builder/scratch/old-notes.md", "builder/scratch/pr-12", "gone"} {
		if slices.Contains(left, rel) {
			t.Errorf("%s is still there after the apply", rel)
		}
	}
	for _, rel := range []string{"builder/scratch/recent.md", "builder/scratch/pr-13", "builder/scratch/pr-14", "builder/scratch/pr-15", "builder/session.json", "hub/scratch/old.log"} {
		if !slices.Contains(left, rel) {
			t.Errorf("%s was deleted, and it was to stay", rel)
		}
	}
}

// A liveness that can't be read keeps the folder (R5), and Only plans one
// agent's folder as an orphan, as remove asks once the roster no longer
// names it; a missing agents folder is nothing to prune.
func TestPruneOnlyAndUnreadLiveness(t *testing.T) {
	agents := fixture(t)
	o := options(agents)
	o.Live = func(context.Context, string) (bool, string) {
		return false, "the runtime's own session list could not be read"
	}
	items, err := Plan(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Delete {
			t.Errorf("%s goes while no liveness could be read", it.Path)
		}
	}
	o = options(agents)
	o.Only, o.Gone = "builder", true
	items, err = Plan(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	got := byPath(agents, items)
	if len(got) != 1 || !got["builder"].Orphan || got["builder"].Delete || !strings.Contains(got["builder"].Why, "pr-13 has 2 paths not committed") {
		t.Errorf("remove's prune of builder, whose scratch holds unsaved work: %+v", got)
	}
	if items, err := Plan(context.Background(), Options{Agents: filepath.Join(agents, "nope"), Now: now}); err != nil || len(items) != 0 {
		t.Errorf("no agents folder: %v %v", items, err)
	}
}

// A prune of the whole roster removes the notice files an older skein left
// in the project's state folder, and a prune of one agent leaves them.
//
// What it costs when this fails: two files nothing reads sit in every
// project's state for good, or a stop's prune of one agent reaches past it.
func TestPruneRemovesTheNoticeFilesAnOlderSkeinLeft(t *testing.T) {
	t.Parallel()
	agents := fixture(t)
	for _, name := range leftovers() {
		write(t, filepath.Join(filepath.Dir(agents), name), "{}", now.Add(-time.Hour))
	}
	items, err := Plan(context.Background(), options(agents))
	if err != nil {
		t.Fatal(err)
	}
	got := byPath(agents, items)
	for _, name := range leftovers() {
		it, ok := got[filepath.Join("..", name)]
		if !ok || !it.Delete || !strings.Contains(it.Why, "nothing reads it") {
			t.Errorf("%s: %+v, want it deleted as an older skein's", name, it)
		}
	}
	o := options(agents)
	o.Only = "builder"
	if items, err = Plan(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if slices.Contains(leftovers(), filepath.Base(it.Path)) {
			t.Errorf("a prune of one agent plans %s", it.Path)
		}
	}
	if errs := Apply(byPathItems(got)); len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, name := range leftovers() {
		if _, err := os.Stat(filepath.Join(filepath.Dir(agents), name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
}

// byPathItems is the leftovers' items of got, to apply.
func byPathItems(got map[string]Item) []Item {
	var out []Item
	for _, name := range leftovers() {
		out = append(out, got[filepath.Join("..", name)])
	}
	return out
}
