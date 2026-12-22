package lifecycle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dotDotBySpelling is whether this system takes a .. by its spelling, before
// it opens anything: it finds the folder above a name that is not there,
// where a system that walks each name finds nothing.
func dotDotBySpelling(t *testing.T, root string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(root, "missing") + string(filepath.Separator) + "..")
	return err == nil
}

// A path is read by its real one, each link followed and a
// .. walked over the part that exists as the system walks it, the part not
// made yet kept under it, so a folder reached through a link and the same
// folder by its real path are one, made or not. What can't be read is
// refused, never read by its spelling: a .. among the names not made yet,
// which a link made there later would lead elsewhere, a loop of links, and
// a folder on the way skein may not read. These were paths.Real's cases;
// the two with a .. in a missing tail answered by spelling there. Where the
// system itself takes a .. by its spelling (dotDotBySpelling), that is its
// walk: a/link/.. is a, and a .. after a name not made yet names one folder
// whatever is made there later, so it is answered and not refused.
//
// What it costs when this fails: a guard reads an agent's folder not made
// yet, under a linked temp folder, as outside the clone it is in, or lets a
// write through to wherever a link made later points.
func TestAPathIsResolvedOrRefused(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mk := func(p string) {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, at string) {
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(root, "real")
	mk(filepath.Join(target, "agents"))
	link(target, filepath.Join(root, "link"))
	mk(filepath.Join(root, "a"))
	mk(filepath.Join(root, "b", "c"))
	link(filepath.Join(root, "b", "c"), filepath.Join(root, "a", "link"))
	l := filepath.Join(root, "link")
	spelt := dotDotBySpelling(t, root)
	// links before "..": a/link -> b/c, a/link/.. is b, as the system has it
	above := filepath.Join(root, "b")
	if spelt {
		above = filepath.Join(root, "a")
	}
	for in, want := range map[string]string{
		l:                                       target,
		filepath.Join(l, "agents"):              filepath.Join(target, "agents"),
		filepath.Join(l, "agents", "b", "deep"): filepath.Join(target, "agents", "b", "deep"),
		l + "/agents/../x":                      filepath.Join(target, "x"),
		root + "/no/such/folder":                filepath.Join(root, "no", "such", "folder"),
		root + "/a/link/..":                     above,
	} {
		if got, err := Resolved(in); err != nil || got != want {
			t.Errorf("resolved(%s) = %s %v, want %s", in, got, err, want)
		}
	}

	link(filepath.Join(root, "loop2"), filepath.Join(root, "loop1"))
	link(filepath.Join(root, "loop1"), filepath.Join(root, "loop2"))
	locked := filepath.Join(root, "locked")
	mk(filepath.Join(locked, "in"))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) // so TempDir can remove it
	refused := []string{filepath.Join(root, "loop1", "x")}
	missing := map[string]string{
		root + "/a/link/../new/..":     filepath.Join(root, "a"),           // a .. among names not made yet
		root + "/a/link/../c/new/../x": filepath.Join(root, "a", "c", "x"), // the same, deeper
	}
	for in, want := range missing {
		if !spelt {
			refused = append(refused, in)
		} else if got, err := Resolved(in); err != nil || got != want {
			t.Errorf("resolved(%s) = %s %v, want %s, as this system spells it", in, got, err, want)
		}
	}
	if _, err := os.ReadDir(locked); err != nil { // root reads a folder whatever its mode
		refused = append(refused, filepath.Join(locked, "in", "x"))
	}
	for _, in := range refused {
		if got, err := Resolved(in); err == nil {
			t.Errorf("resolved(%s) = %s, want a refusal", in, got)
		}
	}
}

// A workspace whose folder can't be resolved is not made: the guard
// says it cannot tell where the folder is, and writes nothing.
//
// What it costs when this fails: skein makes a worktree at agents/new/../x
// by its spelling, and a link made at agents/new later puts it elsewhere.
func TestAWorkspaceWhoseFolderCantBeResolvedIsNotMade(t *testing.T) {
	t.Parallel()
	if dotDotBySpelling(t, ".") {
		t.Skip("this system takes a .. by its spelling, so agents/new/../builder-2 is agents/builder-2 whatever is made at agents/new") //nolint:forbidigo // tests.admission.5: no link made later moves the folder here, so there is nothing unresolvable to refuse
	}
	w := want("builder-2")
	w.Dir = filepath.Join(w.Agents, "new") + "/../builder-2"
	n := Decide(context.Background(), reads(), w, time.Now())
	if n.Make != nil || !strings.Contains(n.Blocked, "cannot tell where") || !strings.Contains(n.Blocked, "nothing written") {
		t.Errorf("an unresolvable folder: %+v", n)
	}
}
