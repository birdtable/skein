package repo

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A file of the repository as the tests read it: its content and mode.
type treeFile struct {
	Data []byte
	Mode fs.FileMode
}

var (
	treeWalks atomic.Int32
	treeOnce  = sync.OnceValues(readTree)
)

// readTree reads the repository once, in this process: every file below
// its root that git would list (git ls-files --cached --others
// --exclude-standard), its .git and each .gitignore's paths left out, with
// its content. No child runs . Every test of the package that
// looks at the tree reads this one result.
func readTree() (map[string]treeFile, error) {
	treeWalks.Add(1)
	root := filepath.Join("..", "..", "..")
	out := map[string]treeFile{}
	var rules []ignoreRule
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p) //nolint:errcheck // p is below root
		rel = filepath.ToSlash(rel)
		if d.Name() == ".git" { // a folder in a clone, a file in a worktree: git lists neither
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if rel != "." && ignored(rules, rel, true) {
				return fs.SkipDir
			}
			if b, err := os.ReadFile(filepath.Join(p, ".gitignore")); err == nil { //nolint:gosec // the repository's own ignore file
				rules = append(rules, parseIgnore(strings.TrimPrefix(rel, "."), b)...)
			}
			return nil
		}
		if ignored(rules, rel, false) {
			return nil
		}
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			return nil //nolint:nilerr // a symlink, or a file gone since the walk listed it
		}
		if b, err := os.ReadFile(p); err == nil { //nolint:gosec // a file of the repository
			out[rel] = treeFile{b, info.Mode()}
		}
		return nil
	})
	return out, err
}

// An ignoreRule is one line of a .gitignore, as git reads it: a glob
// matched below the folder its file is in (base), against the path when
// it holds a slash and against the name when it does not, for folders only
// when it ends in one, and negated by a leading !.
type ignoreRule struct {
	base, glob          string
	neg, dirOnly, whole bool
}

// parseIgnore is the rules of a .gitignore in the folder base ("" for the
// root), in the file's order.
func parseIgnore(base string, b []byte) []ignoreRule {
	var out []ignoreRule
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, " \r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r := ignoreRule{base: strings.TrimPrefix(base, "/")}
		if r.neg = strings.HasPrefix(line, "!"); r.neg {
			line = line[1:]
		}
		if r.dirOnly = strings.HasSuffix(line, "/"); r.dirOnly {
			line = strings.TrimSuffix(line, "/")
		}
		r.whole = strings.Contains(line, "/")
		r.glob = strings.TrimPrefix(line, "/")
		out = append(out, r)
	}
	return out
}

// ignored is whether rel, a path below the root, is ignored by rules: the
// last rule that matches decides, as in git.
func ignored(rules []ignoreRule, rel string, dir bool) bool {
	out := false
	for _, r := range rules {
		sub := rel
		if r.base != "" {
			var below bool
			if sub, below = strings.CutPrefix(rel, r.base+"/"); !below {
				continue
			}
		}
		if r.dirOnly && !dir {
			continue
		}
		name := sub
		if !r.whole {
			name = path.Base(sub)
		}
		if ok, _ := path.Match(r.glob, name); ok { //nolint:errcheck // a bad pattern matches nothing, as in git
			out = !r.neg
		}
	}
	return out
}

// repoTree is the repository's files by path below its root, read once per
// process.
func repoTree(t *testing.T) map[string]treeFile {
	t.Helper()
	files, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("the repository read as no files, so this checked nothing")
	}
	return files
}

// filesIn are the paths of the tree for which want holds, sorted.
func filesIn(t *testing.T, want func(rel string) bool) []string {
	t.Helper()
	var out []string
	for rel := range repoTree(t) {
		if want(rel) {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return out
}

// indexModes is each file below dir in git's index with the mode git keeps for it (100755 for one
// that can be run), which a checkout on Windows has no bit to show.
func indexModes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out, code := isolate.Exec(t, filepath.Join("..", "..", ".."), nil, "", "git", "ls-files", "--stage", "--", dir)
	if code != 0 {
		t.Fatalf("git ls-files --stage %s: exit %d\n%s", dir, code, out)
	}
	modes := map[string]string{}
	for line := range strings.Lines(out) {
		if what, name, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
			modes[name], _, _ = strings.Cut(what, " ")
		}
	}
	return modes
}

// A new test that walks the tree again, or lists it, is the second read this
// package was changed to avoid.
//
// What it costs when this fails: every such test reads the repository's
// 1,600 files again, and tooling/repo grows with each, as it did to 53 s.
func TestTheTreeIsReadOnceAndNoTestWalksItAgain(t *testing.T) {
	t.Parallel()
	files := repoTree(t)
	if n := treeWalks.Load(); n != 1 {
		t.Errorf("the tree was read %d times in this process", n)
	}
	var again []string
	for rel, f := range files {
		if strings.HasPrefix(rel, "internal/tooling/repo/") && strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel[len("internal/tooling/repo/"):], "/") {
			if rel != "internal/tooling/repo/walk_test.go" && rel != "internal/tooling/repo/docs_tests_test.go" && walksTheTree(f.Data) {
				again = append(again, rel)
			}
		}
	}
	slices.Sort(again)
	if len(again) > 0 {
		t.Errorf("these tests read the tree themselves: use repoTree (walk_test.go): %v", again)
	}
	if !walksTheTree([]byte("err := filepath.WalkDir(root, fn)\n")) || !walksTheTree([]byte(`exec.Command("git", "ls-files", "-z")`)) || walksTheTree([]byte("repoTree(t)\n")) {
		t.Error("the scan does not tell a second walk from a read of the shared one")
	}
}

// walksTheTree is whether src reads the folder or lists git's files itself.
func walksTheTree(src []byte) bool {
	return bytes.Contains(src, []byte("filepath.WalkDir(")) || bytes.Contains(src, []byte(`"ls-files"`)) || bytes.Contains(src, []byte("repocheck.Tracked("))
}

// goSource is a non-test Go file under cmd or internal, outside testdata and node_modules.
func goSource(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
		return false
	}
	if !strings.HasPrefix(rel, "cmd/") && !strings.HasPrefix(rel, "internal/") {
		return false
	}
	return !strings.Contains(rel, "/testdata/") && !strings.Contains(rel, "/node_modules/")
}
