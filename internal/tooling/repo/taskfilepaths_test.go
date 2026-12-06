package repo

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// taskfilePackages are the package paths Taskfile.yml names, ./internal/...
// and ./cmd/..., as written, with a template's (holding "{{") and a
// placeholder's (after "<", as PKG=<./internal/package/>) left out.
func taskfilePackages(text string) []string {
	re := regexp.MustCompile(`(^|[^<\w./{}-])(\./(?:internal|cmd)/[A-Za-z0-9_./-]+)`)
	var out []string
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(out, m[2]) {
			out = append(out, m[2])
		}
	}
	slices.Sort(out)
	return out
}

// packageDir is a package path's folder in the tree: ./internal/x/... is
// internal/x, ./cmd/skein/ is cmd/skein.
func packageDir(p string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(p, "./"), "/..."), "/")
}

// Test (#896): every package path Taskfile.yml names is a folder of the tree
// holding a Go file. go test of a pattern that matches nothing only warns
// ("matched no packages") and passes, so a package that moved left a member
// running less than it says, as linked-tmp ran ./internal/launcher/... for
// the launcher's folder guard after the guard had moved to
// internal/adapters/launcher/superset.
//
// What it costs when this fails: a member, linked-tmp or another, goes green
// over a package that is not there, and the tests it was meant to run never run.
func TestEveryPackagePathTheTaskfileNamesExists(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	named := taskfilePackages(string(tree["Taskfile.yml"].Data))
	if len(named) < 10 {
		t.Fatalf("Taskfile.yml names %d package paths, %v: the reading missed them", len(named), named)
	}
	for _, p := range named {
		dir, held := packageDir(p), false
		for rel := range tree {
			if strings.HasSuffix(rel, ".go") && (path.Dir(rel) == dir || strings.HasSuffix(p, "/...") && strings.HasPrefix(rel, dir+"/")) {
				held = true
				break
			}
		}
		if !held {
			t.Errorf("Taskfile.yml names %s, and no Go file is in %s: say where the package went", p, dir)
		}
	}
}

// linkedPackages is LINKED_PKGS's list in Taskfile.yml, and whether
// linked-tmp's command runs it.
func linkedPackages(text string) ([]string, bool) {
	var list []string
	in := false
	for l := range strings.SplitSeq(text, "\n") {
		switch {
		case strings.HasPrefix(l, "  LINKED_PKGS: >-"):
			in = true
		case in && strings.HasPrefix(l, "    ./"):
			list = append(list, strings.Fields(l)...)
		case in:
			in = false
		}
	}
	return list, strings.Contains(text, "-timeout {{.LINKED_TIMEOUT}} {{.LINKED_PKGS}}")
}

// Test (#896, B-670): linked-tmp runs, under a TMPDIR reached through a link,
// the tests of every package whose code resolves a folder through its links
// (confine.Resolve, filepath.EvalSymlinks), outside the tests and the
// tooling: such a package reads a folder one way under a link and another
// without, so a guard that compares the two spellings is only seen there. Its
// command runs LINKED_PKGS, the list this reads.
//
// What it costs when this fails: a package gains a folder guard, or one
// moves, and the linked run never runs its tests, as it ran three package
// groups while the guards had spread to a dozen.
func TestLinkedTmpRunsEveryPackageThatResolvesAFolder(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	list, runs := linkedPackages(string(tree["Taskfile.yml"].Data))
	if len(list) == 0 || !runs {
		t.Fatalf("linked-tmp's command does not run LINKED_PKGS (%d packages read)", len(list))
	}
	covered := func(dir string) bool {
		for _, p := range list {
			if d := packageDir(p); d == dir || strings.HasSuffix(p, "/...") && strings.HasPrefix(dir, d+"/") {
				return true
			}
		}
		return false
	}
	resolves := regexp.MustCompile(`confine\.Resolve\(|filepath\.EvalSymlinks\(`)
	var missing []string
	for rel, f := range tree {
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/tooling/") ||
			strings.Contains(rel, "/testdata/") || !resolves.Match(f.Data) {
			continue
		}
		if dir := path.Dir(rel); !covered(dir) && !slices.Contains(missing, dir) {
			missing = append(missing, dir)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 {
		t.Errorf("these packages resolve a folder through its links and linked-tmp does not run them; add each to LINKED_PKGS in Taskfile.yml: %v", missing)
	}
}
