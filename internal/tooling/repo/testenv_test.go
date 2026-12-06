package repo

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// passesEnv is a line that hands this process's environment on whole.
var passesEnv = regexp.MustCompile(`os\.Environ\(\)`)

// cleaned is os.Environ() handed to go-testkit's Clean, which gives a child
// only what the package's Main lets through.
var cleaned = regexp.MustCompile(`testkit\.Clean\(os\.Environ\(\)\)`)

// notAChild is the mark on a line that reads the environment and starts
// nothing with it.
const notAChild = "// not a child's environment"

// envLeaks are the lines of src that pass os.Environ() on unfiltered.
func envLeaks(src string) []string {
	var out []string
	for _, line := range strings.Split(src, "\n") {
		if t := strings.TrimSpace(line); passesEnv.MatchString(cleaned.ReplaceAllString(line, "")) && !strings.HasPrefix(t, "//") && !strings.Contains(line, notAChild) {
			out = append(out, t)
		}
	}
	return out
}

// The scan is red on a child given os.Environ(), green on it cleaned by
// testkit and on a marked read.
func TestTheScanCatchesAnEnvironmentPassedOn(t *testing.T) {
	for name, c := range map[string]struct {
		src  string
		want int
	}{
		"a child given the environment": {"c.Env = append(os.Environ(), \"X=1\")\n", 1},
		"cleaned by testkit":            {"c.Env = append(testkit.Clean(os.Environ()), \"X=1\")\n", 0},
		"cleaned, then whole again":     {"c.Env = append(testkit.Clean(os.Environ()), os.Environ()...)\n", 1},
		"a marked read":                 {"p := colorprofile.Env(os.Environ()) " + notAChild + "\n", 0},
		"a comment":                     {"// os.Environ() is the run's\n", 0},
	} {
		if got := len(envLeaks(c.src)); got != c.want {
			t.Errorf("%s: %d leaks, want %d", name, got, c.want)
		}
	}
}

// No test, and no test helper, hands a child this process's
// environment whole: it carries the agent's or lander's SKEIN_ and GIT_
// variables. A child is given testkit.Clean(os.Environ()), the environment
// its package's Main lets through.
//
// What it costs when this fails: a lander's SKEIN_BIN, SKEIN_PROJECT or git
// -c reaches a test through a new helper, and the push hook fails a tree
// that passes from a shell.
func TestNoTestPassesItsEnvironmentOn(t *testing.T) {
	tree := repoTree(t)
	n := 0
	for _, rel := range filesIn(t, func(rel string) bool {
		test := strings.HasSuffix(rel, "_test.go") || (strings.HasPrefix(rel, "internal/tooling/") && strings.HasSuffix(rel, ".go"))
		return test && rel != "internal/tooling/repo/testenv_test.go"
	}) {
		n++
		for _, line := range envLeaks(string(tree[rel].Data)) {
			t.Errorf("%s: %s: give the child testkit.Clean(os.Environ()), or mark a read %q", rel, line, notAChild)
		}
	}
	if n == 0 {
		t.Error("no test file was read, so this checked nothing")
	}
}

// startsAChild is test code that starts a process: exec's own, or one of
// clitest's runs of the binary or of git.
var startsAChild = regexp.MustCompile(`exec\.Command(Context)?\(|clitest\.(Run|RunIn|RunStdin|Start|Pushed)\(`)

// isolatesItsTests is a TestMain's call that isolates its package's tests:
// go-testkit's Main.
var isolatesItsTests = regexp.MustCompile(`\btestkit\.Main\(`)

// Every test package whose tests start a child calls testkit.Main in its
// TestMain, so the child and the package's own
// reads inherit nothing of the agent or lander that runs the tests.
//
// What it costs when this fails: a new test package that runs git or skein
// reads the lander's SKEIN_BIN, git -c or HOME, and its push fails a tree
// that passes from a shell.
func TestEveryPackageThatStartsAChildIsolatesItsTests(t *testing.T) {
	tree := repoTree(t)
	starts, isolates := map[string]bool{}, map[string]bool{}
	for _, p := range filesIn(t, func(rel string) bool {
		return strings.HasPrefix(rel, "internal/") && strings.HasSuffix(rel, "_test.go")
	}) {
		b := tree[p].Data
		dir := filepath.ToSlash(filepath.Dir(p))
		if startsAChild.Match(b) {
			starts[dir] = true
		}
		if isolatesItsTests.Match(b) {
			isolates[dir] = true
		}
	}
	if len(starts) == 0 {
		t.Fatal("no test package starts a child, so this checked nothing")
	}
	for dir := range starts {
		if !isolates[dir] {
			t.Errorf("%s: its tests start a child, and no TestMain calls testkit.Main", dir)
		}
	}
}

// isolate imports nothing of the module, so a package whose TestMain calls
// it is re-run only for its own changes, never for every change that
// reaches the binary through clitest. The layers test lets tooling
// import anything, so this holds isolate to its own rule.
//
// What it costs when this fails: isolate imports one package of the module,
// and every package that isolates its tests is re-run with it again.
func TestIsolateImportsNothingOfTheModule(t *testing.T) {
	module, imports := goImports(t)
	pkg := module + "/internal/tooling/isolate"
	deps, ok := imports[pkg]
	if !ok {
		t.Fatalf("go list found no %s, so this checked nothing", pkg)
	}
	for _, d := range deps {
		if d == module || strings.HasPrefix(d, module+"/") {
			t.Errorf("internal/tooling/isolate imports %s: it imports nothing of the module", strings.TrimPrefix(d, module+"/"))
		}
	}
}

// Every test package of the module, on every system it builds for, has a
// TestMain that calls testkit.Main, or says in a //testkit:unisolated line
// why it does not (#3449). The scan above catches a package that starts a
// child; this one catches a package whose own reads take the run's HOME, XDG
// folders or SKEIN_ variables, which starts nothing.
//
// What it costs when this fails: a new package reads the agent's or the
// lander's state through its HOME, and passes or fails by whose run it is.
func TestEveryTestPackageCallsTestkitMain(t *testing.T) {
	t.Parallel()
	testkit.RequireMain(t, "github.com/birdtable/skein/...")
}
