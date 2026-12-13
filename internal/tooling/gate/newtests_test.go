package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

const newTestsFile = `package p

import "testing"

func helper() int { return 1 }

// TestKept is left alone by the branch.
func TestKept(t *testing.T) {
	_ = helper()
}

// TestChanged has a line the branch changed.
func TestChanged(t *testing.T) {
	_ = 2
}

func TestRemovedFrom(t *testing.T) {
	_ = 3
	_ = 4
}

func Testlower(t *testing.T) {}

func TestNotATest(b *testing.B) {}
`

// Test: the member runs a Test function whose own lines the branch added to, or removed a line
// from, and no other: not one whose neighbour changed, nor a helper the tests call, nor a
// function go test would not run as a test. A test file in testdata, or one this system does not
// build, is left out.
//
// What it costs when this fails: the push runs tests the branch never touched (minutes at load),
// or leaves out the test it changed, whose first shuffled run is then the drain's.
func TestNewTestsAreTheTestsWhoseOwnLinesChanged(t *testing.T) {
	t.Parallel()
	diff := strings.Join([]string{
		"diff --git a/p/p_test.go b/p/p_test.go",
		"--- a/p/p_test.go",
		"+++ b/p/p_test.go",
		"@@ -5 +5 @@ func helper",        // helper's line: no test
		"@@ -12 +10,0 @@",                // a line removed after TestKept's closing brace, outside it
		"@@ -14 +14 @@ func TestChanged", // inside TestChanged
		"@@ -20 +19,0 @@",                // a line removed from TestRemovedFrom, between 19 and 20
		"@@ -22 +22 @@",                  // Testlower: not a test
		"@@ -24 +24 @@",                  // TestNotATest takes a *testing.B
		"diff --git a/p/testdata/x_test.go b/p/testdata/x_test.go",
		"+++ b/p/testdata/x_test.go",
		"@@ -0,0 +1,3 @@",
		"diff --git a/q/q_other_test.go b/q/q_other_test.go",
		"+++ b/q/q_plan9_test.go",
		"@@ -0,0 +1,5 @@",
		"+++ b/p/p.go",
		"@@ -1 +1 @@",
	}, "\n")
	files := map[string]string{"p/p_test.go": newTestsFile, "q/q_plan9_test.go": "package q\n\nimport \"testing\"\n\nfunc TestPlan9(t *testing.T) {}\n"}
	got, err := touchedTests(changedSpans(diff), func(name string) ([]byte, error) {
		s, ok := files[name]
		if !ok {
			return nil, fmt.Errorf("read %s, which the test does not hold", name)
		}
		return []byte(s), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"./p": {"TestChanged", "TestRemovedFrom"}}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("new tests %v, want %v", got, want)
	}
}

func events(lines ...string) []byte {
	return []byte(strings.Join(lines, "\n") + "\n")
}

func passes(name string, n int) []string {
	out := make([]string, 0, n)
	for range n {
		out = append(out, `{"Action":"pass","Package":"p","Test":"`+name+`"}`)
	}
	return out
}

// Test: each named test must pass every one of its ten shuffled runs. One that failed any is red
// with its output; one that never ran is red as "none ran", since a -run pattern that matches
// nothing proves nothing; one that skipped on this system is said and is not red; a subtest's
// events count for nothing of their own.
//
// What it costs when this fails: a push is green over a test that never ran, or that failed once
// in ten, and the drain's hosted run is the first to see it.
func TestEachNewTestPassesAllTenRunsOrIsRed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		stream []byte
		err    error
		code   int
		says   string
	}{
		{"all ten", events(passes("TestA", 10)...), nil, 0, "ok: ./p TestA, 10 shuffled runs each"},
		{"one failed", events(append(passes("TestA", 9), `{"Action":"output","Package":"p","Test":"TestA","Output":"seen 2\n"}`, `{"Action":"fail","Package":"p","Test":"TestA"}`)...), errors.New("exit status 1"), 1, "seen 2\nred: ./p TestA failed 1 of 10"},
		{"none ran", events(`{"Action":"output","Package":"p","Output":"testing: warning: no tests to run\n"}`, `{"Action":"pass","Package":"p"}`), nil, 1, "red: ./p TestA ran 0 of 10 times (none ran"},
		{"skipped", events(`{"Action":"skip","Package":"p","Test":"TestA"}`), nil, 0, "skipped: ./p TestA skipped on this system"},
		{"a subtest is not its test", events(append(passes("TestA/sub", 10), `{"Action":"fail","Package":"p","Test":"TestA"}`)...), errors.New("exit status 1"), 1, "red: ./p TestA failed 1 of 1"},
		{"a build error", events(`{"Action":"build-output","ImportPath":"p","Output":"p.go:1: undefined: x\n"}`, `{"Action":"fail","Package":"p"}`), errors.New("exit status 1"), 1, "undefined: x"},
	} {
		var out strings.Builder
		o := &lines{w: &out}
		if code := judgeNew("./p", []string{"TestA"}, readNewRun(c.stream), c.err, o); code != c.code || !strings.Contains(out.String(), c.says) {
			t.Errorf("%s: exit %d, want %d, saying %q:\n%s", c.name, code, c.code, c.says, out.String())
		}
	}
}

// Each of new-tests' ten runs has the time a run is given, so the go test
// over all ten holds ten times it: a load that slows every run slows the
// check, and does not use up one shared time limit by the third run.
//
// What it costs when this fails: under load a test whose one run takes 7 s
// fails new-tests on its own deadline, as "ran past 1s", with nothing
// wrong in it.
func TestEachNewTestRunHasItsOwnTime(t *testing.T) {
	t.Parallel()
	a := newTestArgs([]string{"TestA", "TestB"}, false, 30*time.Second)
	if i := slices.Index(a, "-timeout"); i < 0 || a[i+1] != "5m0s" {
		t.Errorf("ten runs of 30 s: %q", a)
	}
	if !slices.Contains(a, "-count=10") || !slices.Contains(a, "^(TestA|TestB)$") || slices.Contains(a, "-race") {
		t.Errorf("args: %q", a)
	}
	if a := newTestArgs([]string{"TestA"}, true, time.Second); !slices.Contains(a, "-race") || a[slices.Index(a, "-timeout")+1] != "10s" {
		t.Errorf("race, ten runs of 1 s: %q", a)
	}
}

// new-tests' budget is the time its tests took, the sum of each run's
// own elapsed time as go test reports it, and not the package's build or
// what its TestMain does before m.Run: it writes that sum for the member's
// budget, and says both it and the wall time, so the builds stay seen.
// Here a TestMain sleeps 3 s before ten runs of a test that does nothing.
//
// What it costs when this fails: a package that builds its programs in
// TestMain reads as over budget for the builds, and the budget says
// nothing of how fast its new tests are.
func TestNewTestsBudgetIsItsTestsTime(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "gate")
	if out, code := isolate.Exec(t, root(t), nil, "", "go", "build", "-o", gate, "./internal/tooling/gate"); code != 0 {
		t.Fatalf("go build the gate: exit %d\n%s", code, out)
	}
	dir := t.TempDir()
	goVersion := strings.TrimPrefix(regexp.MustCompile(`(?m)^go \S+`).FindString(read(t, "go.mod")), "go ")
	write(t, dir, "go.mod", "module plant\n\ngo "+goVersion+"\n")
	write(t, dir, "slow/slow_test.go", "package slow\n\nimport (\n\t\"os\"\n\t\"testing\"\n\t\"time\"\n)\n\n"+
		"func TestMain(m *testing.M) {\n\ttime.Sleep(3 * time.Second)\n\tos.Exit(m.Run())\n}\n\n"+
		"func TestQuick(t *testing.T) {\n\t_ = os.Getpid()\n}\n")
	diff := filepath.Join(t.TempDir(), "new-tests.diff")
	write(t, filepath.Dir(diff), "new-tests.diff", "+++ b/slow/slow_test.go\n@@ -0,0 +13,3 @@\n")
	measured := filepath.Join(t.TempDir(), "new-tests.measured")
	env := append(testkit.Clean(os.Environ()), "GOWORK=off", "GOFLAGS=")
	budgets := write(t, t.TempDir(), "budgets.yaml", "format: 1\nbudgets:\n  - {id: new-tests, limit: 20, reason: \"a fixture\"}\n")
	out, code := isolate.Exec(t, dir, env, "", gate, "new-tests", "-timeout", "30s", "-measured", measured, "-budgets", budgets, diff)
	if code != 0 || !strings.Contains(out, "ok: ./slow TestQuick, 10 shuffled runs each") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	b, err := os.ReadFile(measured) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatalf("no measured time: %v\n%s", err, out)
	}
	if secs, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err != nil || secs >= 2 {
		t.Errorf("measured %q (%v), want the ten runs' time, under 2 s of the 3 s TestMain sleeps", b, err)
	}
	m := regexp.MustCompile(`new-tests: tests (\d+)s of 20s; wall (\d+)s \(builds and warm-up\)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no line with both times:\n%s", out)
	}
	if wall, _ := strconv.Atoi(m[2]); wall < 3 {
		t.Errorf("wall %ss, want at least the 3 s TestMain sleeps:\n%s", m[2], out)
	}
}

// gate since is the second a member's budget counts from: its start, or,
// where the member wrote the seconds its tests took (<id>.measured), that
// many seconds before now, so hatch budget judges the tests' time alone.
//
// What it costs when this fails: new-tests' budget judges the builds and
// TestMain's warm-up again, and reads red on a package that warms first.
func TestABudgetCountsTheMeasuredTimeWhereAMemberWroteOne(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	write(t, out, "new-tests.start", "1000\n")
	write(t, out, "plain.start", "1000\n")
	write(t, out, "new-tests.measured", "14.2\n")
	since := func(id string) int64 {
		var so, se strings.Builder
		if code := sinceOf(out, id, &lines{w: &so}, &lines{w: &se}); code != 0 {
			t.Fatalf("since %s: exit %d: %s", id, code, se.String())
		}
		n, err := strconv.ParseInt(strings.TrimSpace(so.String()), 10, 64)
		if err != nil {
			t.Fatalf("since %s: %q", id, so.String())
		}
		return n
	}
	if got := time.Now().Unix() - since("new-tests"); got < 14 || got > 16 {
		t.Errorf("new-tests counts %d s, want its 14 s of tests", got)
	}
	if got := since("plain"); got != 1000 {
		t.Errorf("a member that measured nothing counts from %d, want its start 1000", got)
	}
	if code := sinceOf(out, "none", &lines{w: io.Discard}, &lines{w: io.Discard}); code != 1 {
		t.Errorf("a member with no start: exit %d, want 1", code)
	}
}
