package repo

// R8: launchers and runtimes each go through one interface. Nothing else
// runs a program: gate/runs.txt names, program by program, the packages that
// start each, and `hatch runs` (runs_test.go) judges the tree against it, the
// starts it reads and the sites where it cannot see the program. os/exec is imported only by a package on one of its
// rows, or one execUnread names. A test file may run what it likes: it never
// ships.

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// runsPath is gate/runs.txt, from this package's folder.
const runsPath = "../../../gate/runs.txt"

// runsPackages is every package on a row of the rules file at p.
func runsPackages(t *testing.T, p string) []string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for l := range strings.SplitSeq(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 1 && !strings.HasPrefix(f[0], "#") {
			for _, pkg := range f[1:] {
				seen[pkg] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// execPackages are the packages R8 lets import os/exec: those gate/runs.txt
// names. hatch reads every start in them, a program or a site it cannot see
// (gate/runs.txt's unseen row), so no package is let in beside the rules.
func execPackages(t *testing.T) []string {
	t.Helper()
	return runsPackages(t, runsPath)
}

// execOutside is every package in imports, path to its non-test imports,
// that imports os/exec and is not in allowed, each a path below the module.
func execOutside(module string, imports map[string][]string, allowed []string) []string {
	var out []string
	for pkg, deps := range imports {
		if slices.Contains(deps, "os/exec") && !slices.Contains(allowed, strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")) {
			out = append(out, pkg)
		}
	}
	slices.Sort(out)
	return out
}

// kernelModules are the modules outside the tree a kernel package may import,
// each with the one kernel package that may, and why. A pure library whose
// work skein would otherwise write itself, never a program, a network or a
// file format (the kernel layer's rule).
var kernelModules = map[string]string{
	// the edit distance under "Did you mean": optimal string alignment, MIT, no
	// dependencies; nearest keeps the pick and the threshold
	"github.com/hbollon/go-edlib": "internal/kernel/nearest",
	// the secrets' shapes: go-run's rules over Go's regexp, gitleaks' ids and
	// patterns, no dependencies; redact keeps skein's own rules beside them
	// and hands the binary's one set to every caller
	"github.com/birdtable/go-run/redact/shape": "internal/kernel/redact",
	// a checked table of endings, each a word with its exit code, and the
	// ending built from it, on fmt and strings alone; ending keeps skein's
	// nine kinds and is the one table every layer names a code by
	"github.com/birdtable/go-run/exit": "internal/kernel/ending",
}

// kernelEscapes are the packages the closure of internal/kernel/... reaches
// that are neither kernel nor the standard library, each as "<from> -> <to>",
// but for a module kernelModules lets its one kernel package import.
// A path is the standard library when its first element has no dot.
func kernelEscapes(module string, imports map[string][]string) []string {
	kernel := module + "/internal/kernel"
	var out []string
	seen := map[string]bool{}
	var walk func(pkg string)
	walk = func(pkg string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		for _, dep := range imports[pkg] {
			switch {
			case dep == kernel || strings.HasPrefix(dep, kernel+"/"):
				walk(dep)
			case !strings.Contains(strings.SplitN(dep, "/", 2)[0], "."):
			case kernelModules[dep] != "" && pkg == module+"/"+kernelModules[dep]:
			default:
				out = append(out, pkg+" -> "+dep)
				if strings.HasPrefix(dep, module+"/") {
					walk(dep)
				}
			}
		}
	}
	for pkg := range imports {
		if pkg == kernel || strings.HasPrefix(pkg, kernel+"/") {
			walk(pkg)
		}
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: a command or a reader calls tmux, claude or
// git itself, and the one interface a test can fake is no longer the only
// way skein reaches the machine.
func TestOnlyThePackagesRunsNamesImportOSExec(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	if !slices.Contains(imports[module+"/internal/adapters/launcher/tmux"], "os/exec") {
		t.Fatal("internal/adapters/launcher/tmux does not import os/exec, so the list was not read as this test thinks")
	}
	for _, pkg := range execOutside(module, imports, execPackages(t)) {
		t.Errorf("%s imports os/exec and is on no row of gate/runs.txt: R8 lets a package run a program only by naming it there, with the program it runs", pkg)
	}
	for _, f := range kernelEscapes(module, imports) {
		t.Errorf("%s: internal/kernel reaches only kernel packages and the standard library", f)
	}
}

// The checks above, against planted packages: a package os/exec is imported
// by with no row, and a kernel package reaching out. hatch's own control, a
// go-proc start of a program the rules give another package, is in
// runs_machine_test.go.
func TestTheExecGuardFindsAPlantedCaller(t *testing.T) {
	const m = "example.com/skein"
	got := execOutside(m, map[string][]string{
		m + "/internal/adapters/launcher/tmux": {"os/exec"},
		m + "/internal/adapters/launcher/ssh":  {"os/exec"},
		m + "/internal/runtime":                {"os/exec"},
		m + "/internal/state":                  {"os/exec", "strings"},
		m + "/internal/view":                   {"net/http"},
	}, []string{"internal/adapters/launcher/tmux"})
	want := []string{m + "/internal/adapters/launcher/ssh", m + "/internal/runtime", m + "/internal/state"}
	if !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
	esc := kernelEscapes(m, map[string][]string{
		m + "/internal/kernel/paths": {"os", "golang.org/x/sys/unix"},
		m + "/internal/kernel/spec":  {m + "/internal/kernel/paths", m + "/internal/domain/state"},
		m + "/internal/domain/state": {"strings"},
		// the one kernel package kernelModules names passes; another importing the same module does not
		m + "/internal/kernel/nearest": {"github.com/hbollon/go-edlib"},
		m + "/internal/kernel/names":   {"github.com/hbollon/go-edlib"},
	})
	wantEsc := []string{m + "/internal/kernel/names -> github.com/hbollon/go-edlib", m + "/internal/kernel/paths -> golang.org/x/sys/unix", m + "/internal/kernel/spec -> " + m + "/internal/domain/state"}
	if !slices.Equal(esc, wantEsc) {
		t.Errorf("kernel escapes %v, want %v", esc, wantEsc)
	}
}

// gitWrites are the git subcommands that change a repository, its refs or a
// worktree, which internal/adapters/git must not name: its writes are
// `clone` and `worktree add`, `merge`
// only as `merge --ff-only`, `config` only as `config --local core.bare false`, the roster clone's fast-forward (the
// operator's ruling of 29 Oct, option A, on #657:
// https://github.com/birdtable/skein/issues/657#issuecomment-6499019217),
// and `remove` only as `worktree remove --`, never forced (R3).
var gitWrites = []string{"remove", "push", "checkout", "switch", "reset", "clean", "prune", "move", "rm", "commit", "merge", "rebase",
	"fetch", "pull", "branch", "tag", "update-ref", "config", "gc", "stash", "restore", "init", "lock", "unlock", "repair", "--force", "-f"}

// worktreeRemove is the one form a remove may take there: the words of
// git worktree remove, then the folder after --, with nothing between that
// could force it.
const worktreeRemove = `"worktree", "remove", "--"`

// coreBare is the one form a config write may take there: core.bare set
// back to false in the clone's own config, for a fleet clone with a work
// tree that a repo's hook wrote bare (UnflipBare). No other key, no other
// value, no other file.
const coreBare = `"config", "--local", "core.bare", "false"`

// ffOnly is the one form a merge may take there, argument for argument:
// FastForwardArgv's (#663's review: "merge", "--ff-only", "--no-ff" passed
// a check that read the first two only).
const ffOnly = `"merge", "--ff-only", "--quiet", "refs/remotes/origin/"+branch)`

// writesBeyondAdd is each string literal in src that names a git write
// other than clone, worktree add, merge --ff-only and worktree remove, and
// each of the first three it lacks.
func writesBeyondAdd(src string) []string {
	var out []string
	for _, w := range gitWrites {
		n := strings.Count(src, `"`+w+`"`)
		switch w {
		case "merge":
			n -= strings.Count(src, ffOnly)
		case "remove":
			n -= strings.Count(src, worktreeRemove)
		case "config":
			n -= strings.Count(src, coreBare)
		}
		if n > 0 {
			out = append(out, w)
		}
	}
	if !strings.Contains(src, ffOnly) {
		out = append(out, "no merge --ff-only")
	}
	if !strings.Contains(src, `"worktree", "add"`) {
		out = append(out, "no worktree add")
	}
	if !strings.Contains(src, `"clone"`) {
		out = append(out, "no clone")
	}
	return out
}

// What it costs when this fails: skein resets, merges, pushes or forces a
// remove in a repository, where it was let clone, add a worktree,
// fast-forward its roster's clone and take away a clean worktree, and
// nothing else (R3, R8).
func TestTheGitAdapterRunsOnlyCloneAndWorktreeAdd(t *testing.T) {
	ff := `append(x, "merge", "--ff-only", "--quiet", "refs/remotes/origin/"+branch)`
	if got := writesBeyondAdd(`args := []string{"clone", "worktree", "add", "-b"}; ` + ff + `; _ = []string{"worktree", "remove", "--"}`); len(got) != 0 {
		t.Fatalf("a worktree remove is read as %v", got)
	}
	for planted, want := range map[string][]string{
		`_ = []string{"remove"}`:                                   {"remove"},
		`_ = []string{"worktree", "remove", "--force"}`:            {"remove", "--force"},
		`_ = []string{"worktree", "remove", "-f", "--"}`:           {"remove", "-f"},
		`_ = []string{"worktree", "prune"}`:                        {"prune"},
		`_ = []string{"config", "--local", "core.bare", "true"}`:   {"config"},
		`_ = []string{"config", "--global", "core.bare", "false"}`: {"config"},
		`_ = []string{"config", "--local", "core.hooksPath", "x"}`: {"config"},
	} {
		if got := writesBeyondAdd(`args := []string{"clone", "worktree", "add", "-b"}; ` + ff + `; ` + planted); !slices.Equal(got, want) {
			t.Fatalf("a planted %s is read as %v, want %v", planted, got, want)
		}
	}
	for _, planted := range []string{`_ = []string{"merge", "--no-ff"}`, `_ = []string{"merge", "--ff-only", "--no-ff"}`, `_ = []string{"merge", "--ff-only", "-s", "ours"}`} {
		if got := writesBeyondAdd(`args := []string{"clone", "worktree", "add"}; ` + ff + `; ` + planted); !slices.Equal(got, []string{"merge"}) {
			t.Fatalf("a planted merge %s is read as %v", planted, got)
		}
	}
	dir := filepath.Join("..", "..", "adapters", "git")
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no source in %s: %v", dir, err)
	}
	var src strings.Builder
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) //nolint:gosec // a tracked source file
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	if got := writesBeyondAdd(src.String()); len(got) > 0 {
		t.Errorf("internal/adapters/git names %s: its writes are git clone, git worktree add, git merge --ff-only and git worktree remove, never forced", strings.Join(got, ", "))
	}
}
