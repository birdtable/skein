package main

import (
	"context"
	"errors"
	"fmt"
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
		{"cut at its time limit", events(`{"Action":"output","Package":"p","Test":"TestA","Output":"panic: test timed out after 3m0s\n"}`, `{"Action":"fail","Package":"p"}`), errors.New("exit status 1"), 1, "panic: test timed out after 3m0s\nred: ./p TestA ran 0 of 10 times: go test exit status 1"},
		{"none ran", events(`{"Action":"output","Package":"p","Output":"testing: warning: no tests to run\n"}`, `{"Action":"pass","Package":"p"}`), nil, 1, "red: ./p TestA ran 0 of 10 times (none ran"},
		{"skipped", events(`{"Action":"skip","Package":"p","Test":"TestA"}`), nil, 0, "skipped: ./p TestA skipped on this system"},
		{"a subtest is not its test", events(append(passes("TestA/sub", 10), `{"Action":"fail","Package":"p","Test":"TestA"}`)...), errors.New("exit status 1"), 1, "red: ./p TestA failed 1 of 1"},
		{"a build error", events(`{"Action":"build-output","ImportPath":"p","Output":"p.go:1: undefined: x\n"}`, `{"Action":"fail","Package":"p"}`), errors.New("exit status 1"), 1, "undefined: x"},
	} {
		var out strings.Builder
		o := &lines{w: &out}
		if code := judgeNew("./p", []string{"TestA"}, map[string]int{"TestA": newTestRuns}, readNewRun(c.stream), c.err, o); code != c.code || !strings.Contains(out.String(), c.says) {
			t.Errorf("%s: exit %d, want %d, saying %q:\n%s", c.name, code, c.code, c.says, out.String())
		}
	}
}

// Test: a changed test whose run takes longer than slowTest, an acceptance case that runs the
// binary, runs twice and not ten times, is said with its time and its count, and that time is left
// out of new-tests' budget; a quick one beside it in the same package still runs ten times, and
// the budget judges its time alone (its start is set that long before now).
//
// What it costs when this fails: a push or a drain that changes an acceptance case is red over
// new-tests' 20 s budget with no test failing, ten runs of 30 s each (drain 81), and the change
// waits; or a slow case is repeated ten times and the push takes five minutes.
func TestASlowChangedTestRunsTwiceAndItsTimeIsLeftOutOfTheBudget(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, "p", "p_test.go")
	src := "package p\n\nimport \"testing\"\n\nfunc TestQuick(t *testing.T) {}\n\nfunc TestSlow(t *testing.T) {}\n"
	// slashes, as git writes a diff's paths on every system
	diff := "+++ b/" + filepath.ToSlash(file) + "\n@@ -0,0 +1,7 @@\n"
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new-tests.diff"), []byte(diff), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new-tests.start"), []byte("1000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pass := func(name string, secs float64, n int) []string {
		out := make([]string, 0, n)
		for range n {
			out = append(out, fmt.Sprintf(`{"Action":"pass","Package":"p","Test":%q,"Elapsed":%g}`, name, secs))
		}
		return out
	}
	var asked []string
	run := func(_ context.Context, args []string) ([]byte, error) {
		asked = append(asked, strings.Join(args, " "))
		switch {
		case slices.Contains(args, "-count=2"):
			return events(append(append(pass("TestQuick", 0.1, 2), pass("TestSlow", 30, 2)...), `{"Action":"pass","Package":"p","Elapsed":61}`)...), nil
		case slices.Contains(args, "-count=8") && slices.Contains(args, "^(TestQuick)$"):
			return events(append(pass("TestQuick", 0.1, 8), `{"Action":"pass","Package":"p","Elapsed":1}`)...), nil
		}
		return nil, fmt.Errorf("asked %v", args)
	}
	var out, errs strings.Builder
	code := newTests(t.Context(), dir, []string{"-timeout", "60s", filepath.Join(dir, "new-tests.diff")}, testDoors{run, noFleet}, &lines{w: &out}, &lines{w: &errs})
	if code != 0 || len(asked) != 2 {
		t.Fatalf("exit %d, go test asked %d times, want 0 and 2 (two runs of both, eight more of the quick one):\n%s\n%s\n%s", code, len(asked), strings.Join(asked, "\n"), out.String(), errs.String())
	}
	for _, says := range []string{
		"slow: ./" + filepath.ToSlash(filepath.Dir(file)) + " TestSlow took 30 s a run, over 5 s: 2 shuffled runs, not 10, and new-tests' budget leaves them out",
		"ok: ./" + filepath.ToSlash(filepath.Dir(file)) + " TestQuick 10, TestSlow 2 shuffled runs",
		"new-tests: 60 s of slow tests left out of its budget",
	} {
		if !strings.Contains(out.String(), says) {
			t.Errorf("new-tests does not say %q:\n%s", says, out.String())
		}
	}
	got, err := os.ReadFile(filepath.Join(dir, "new-tests.start"))
	at, _ := strconv.ParseInt(strings.TrimSpace(string(got)), 10, 64)
	if ago := time.Now().Unix() - at; err != nil || ago < 1 || ago > 3 {
		t.Errorf("new-tests' start = %q (%v), %d s ago, want the quick test's 1 s: the slow test's 60 s left out of its budget", got, err, ago)
	}
}

// go test's time of a test leaves out its parallel subtests, which run once
// its own function has returned: a case of 30 s in parallel parts reads as 0 s.
// Its run took at least its longest part, so it is a slow test, by run.
//
// What it costs when this fails: a slow test in parallel parts is run ten
// times as a quick one, is cut off at the limit, and reads as a flake.
func TestATestsTimeTakesInItsParallelSubtests(t *testing.T) {
	t.Parallel()
	r := readNewRun([]byte(strings.Join([]string{
		`{"Action":"pass","Package":"p","Test":"TestParts/a","Elapsed":30}`,
		`{"Action":"pass","Package":"p","Test":"TestParts/b/deep","Elapsed":31}`,
		`{"Action":"pass","Package":"p","Test":"TestParts/b","Elapsed":0}`,
		`{"Action":"pass","Package":"p","Test":"TestParts","Elapsed":0}`,
		`{"Action":"pass","Package":"p","Test":"TestParts/a","Elapsed":2}`,
		`{"Action":"fail","Package":"p","Test":"TestParts","Elapsed":0.5}`,
		`{"Action":"pass","Package":"p","Test":"TestInTurn/a","Elapsed":3}`,
		`{"Action":"pass","Package":"p","Test":"TestInTurn","Elapsed":7}`,
	}, "\n")))
	if r.longest["TestParts"] != 31 || r.took["TestParts"] != 33 {
		t.Errorf("TestParts: longest %v s, all %v s, want 31 and 33", r.longest["TestParts"], r.took["TestParts"])
	}
	if r.longest["TestInTurn"] != 7 || r.took["TestInTurn"] != 7 {
		t.Errorf("TestInTurn: longest %v s, all %v s, want its own 7", r.longest["TestInTurn"], r.took["TestInTurn"])
	}
}

// Each run of each of new-tests' tests has the time a run is given, so the
// go test over them holds count times it for each test: a load that slows
// every run slows the check, and does not use up one shared time limit by
// the third run or the third test.
//
// What it costs when this fails: under load a test whose one run takes 7 s
// fails new-tests on its own deadline, as "ran past 1s", with nothing
// wrong in it.
func TestEachNewTestRunHasItsOwnTime(t *testing.T) {
	t.Parallel()
	a := newTestArgs([]string{"TestA", "TestB"}, 10, false, 30*time.Second)
	if i := slices.Index(a, "-timeout"); i < 0 || a[i+1] != "10m0s" {
		t.Errorf("ten runs of two tests of 30 s: %q", a)
	}
	if !slices.Contains(a, "-count=10") || !slices.Contains(a, "^(TestA|TestB)$") || slices.Contains(a, "-race") {
		t.Errorf("args: %q", a)
	}
	if a := newTestArgs([]string{"TestA"}, 2, true, time.Second); !slices.Contains(a, "-race") || a[slices.Index(a, "-timeout")+1] != "2s" {
		t.Errorf("race, two runs of 1 s: %q", a)
	}
}

// new-tests' budget is the time its tests took, the sum of each run's own
// elapsed time as go test reports it, and not the package's build or what
// its TestMain does before m.Run: it sets its start that long before now,
// and says both it and the wall time, so the builds stay seen. Here a
// TestMain sleeps 1 s before ten runs of a test that does nothing.
//
// What it costs when this fails: a package that builds its programs in
// TestMain reads as over budget for the builds, and the budget says
// nothing of how fast its new tests are.
func TestNewTestsBudgetIsItsTestsTime(t *testing.T) {
	t.Parallel()
	gate := testkit.Build("./internal/tooling/gate").Path()
	if gate == "" {
		t.Fatal("go build the gate failed")
	}
	dir := isolate.TempDir(t)
	goVersion := strings.TrimPrefix(regexp.MustCompile(`(?m)^go \S+`).FindString(read(t, "go.mod")), "go ")
	write(t, dir, "go.mod", "module plant\n\ngo "+goVersion+"\n")
	write(t, dir, "slow/slow_test.go", "package slow\n\nimport (\n\t\"os\"\n\t\"testing\"\n\t\"time\"\n)\n\n"+
		"func TestMain(m *testing.M) {\n\ttime.Sleep(time.Second)\n\tos.Exit(m.Run())\n}\n\n"+
		"func TestQuick(t *testing.T) {\n\t_ = os.Getpid()\n}\n")
	files := isolate.TempDir(t)
	diff := write(t, files, "new-tests.diff", "+++ b/slow/slow_test.go\n@@ -0,0 +13,3 @@\n")
	write(t, files, "new-tests.start", "1000\n")
	budgets := write(t, files, "budgets.yaml", "format: 1\nbudgets:\n  - {id: new-tests, limit: 20, reason: \"a fixture\"}\n")
	env := append(testkit.Clean(os.Environ()), "GOWORK=off", "GOFLAGS=")
	out, code := isolate.Exec(t, dir, env, "", gate, "-out", files, "new-tests", "-timeout", "30s", "-budgets", budgets, diff)
	if code != 0 || !strings.Contains(out, "ok: ./slow TestQuick, 10 shuffled runs each") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	b, err := os.ReadFile(filepath.Join(files, "new-tests.start"))
	at, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if ago := time.Now().Unix() - at; err != nil || ago > 1 {
		t.Errorf("start %q (%v), %d s ago, want the ten runs' time, under the 1 s TestMain sleeps", b, err, ago)
	}
	m := regexp.MustCompile(`new-tests: tests (\d+)s of 20s \(1 head\); wall (\d+)s \(builds and warm-up\)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no line with both times:\n%s", out)
	}
	if wall, _ := strconv.Atoi(m[2]); wall < 1 {
		t.Errorf("wall %ss, want at least the 1 s TestMain sleeps:\n%s", m[2], out)
	}
}

// new-tests' budget is its row's 20 s for each head the push carries, a drain's first-parent
// merges since its base (-heads), and a branch with none is one head: 33 s of quick tests is red on
// a builder's branch and green in a drain of four. Its line names both numbers and the heads, and
// the row it writes is the one hatch budget judges, read by the Taskfile's ROW pattern.
//
// What it costs when this fails: a drain that carries four heads, each with tests well inside its
// own 20 s, is red over one fixed total with no test failing (drain 86: 33 s of 20 s), and batching,
// the drain's whole point, is what fails it.
func TestNewTestsBudgetIsTwentySecondsForEachHead(t *testing.T) {
	t.Parallel()
	row := regexp.MustCompile(`\{id: (?P<id>[a-z0-9-]+), limit: (?P<limit>[0-9.]+)`)
	for _, c := range []struct {
		heads []string
		says  string
		limit string
	}{
		{nil, "new-tests: tests 33s of 20s (1 head); wall", "20"},
		{[]string{"-heads", "0"}, "new-tests: tests 33s of 20s (1 head); wall", "20"},
		{[]string{"-heads", "1"}, "new-tests: tests 33s of 20s (1 head); wall", "20"},
		{[]string{"-heads", "4"}, "new-tests: tests 33s of 80s (4 heads); wall", "80"},
	} {
		dir := isolate.TempDir(t)
		file := filepath.Join(dir, "p", "p_test.go")
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		for name, text := range map[string]string{
			file:                                  "package p\n\nimport \"testing\"\n\nfunc TestQuick(t *testing.T) {}\n",
			filepath.Join(dir, "new-tests.diff"):  "+++ b/" + file + "\n@@ -0,0 +1,5 @@\n",
			filepath.Join(dir, "new-tests.start"): "1000\n",
			filepath.Join(dir, "budgets.yaml"):    "format: 1\nbudgets:\n  - {id: new-tests, limit: 20, reason: \"a fixture\"}\n",
		} {
			if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		run := func(_ context.Context, args []string) ([]byte, error) {
			n, _ := strconv.Atoi(strings.TrimPrefix(args[slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "-count=") })], "-count="))
			out := make([]string, 0, n)
			for range n {
				out = append(out, `{"Action":"pass","Package":"p","Test":"TestQuick","Elapsed":3.3}`)
			}
			return events(out...), nil
		}
		args := append(append([]string{"-timeout", "30s", "-budgets", filepath.Join(dir, "budgets.yaml")}, c.heads...), filepath.Join(dir, "new-tests.diff"))
		var out, errs strings.Builder
		if code := newTests(t.Context(), dir, args, testDoors{run, noFleet}, &lines{w: &out}, &lines{w: &errs}); code != 0 || !strings.Contains(out.String(), c.says) {
			t.Errorf("%q: exit %d, want 0 saying %q:\n%s%s", c.heads, code, c.says, out.String(), errs.String())
		}
		got, err := os.ReadFile(filepath.Join(dir, newTestsLimit))
		if m := row.FindStringSubmatch(string(got)); err != nil || m == nil || m[1] != "new-tests" || m[2] != c.limit {
			t.Errorf("%q: the row hatch budget judges = %q (%v), want new-tests' limit %s", c.heads, got, err, c.limit)
		}
	}
	if _, ok := newTestsArgs([]string{"-timeout", "30s", "-heads", "four", "d"}); ok {
		t.Error("a count that is not a number is read")
	}
}

// Test: a callee renamed everywhere shows in each test that calls it as a changed line, and the
// member leaves those tests out: a hunk that only swaps one identifier for another, the same swap
// in two hunks of the diff, is no change to the test. A swap made once, a changed literal or
// argument, and a line added or removed are changes.
//
// What it costs when this fails: one renamed helper puts every test that calls it through ten
// shuffled runs (246 s against 20 s on a branch), or a changed test goes unrun until the drain.
func TestARenamedCalleeIsNoChangeToItsCallers(t *testing.T) {
	t.Parallel()
	hunks := func(pairs ...[2]string) string {
		d := []string{"+++ b/p/p_test.go"}
		for i, p := range pairs {
			d = append(d, "@@ -"+strconv.Itoa(i)+" +"+strconv.Itoa(i)+" @@", "-\t"+p[0], "+\t"+p[1])
		}
		return strings.Join(d, "\n")
	}
	cases := []struct {
		name string
		diff string
		want int // spans left
	}{
		{"one rename in two hunks", hunks([2]string{"old(1)", "fresh(1)"}, [2]string{"old(2)", "fresh(2)"}), 0},
		{"a rename made once", hunks([2]string{"old(1)", "fresh(1)"}), 1},
		{"an argument changed beside the rename", hunks([2]string{"old(1)", "fresh(1)"}, [2]string{"old(2)", "fresh(9)"}), 2},
		{"one name given two new names", hunks([2]string{"old(1)", "fresh(1)"}, [2]string{"old(2)", "other(2)"}), 2},
		{"a line added", "+++ b/p/p_test.go\n@@ -1,0 +2 @@\n+\tfresh(1)", 1},
	}
	for _, c := range cases {
		got := changedSpans(c.diff)["p/p_test.go"]
		if len(got) != c.want {
			t.Errorf("%s: %d spans %v, want %d", c.name, len(got), got, c.want)
		}
	}
}

// A package's runs end at a limit that grows with its changed tests: ten
// changed tests, each run in a process of its own as internal/cli/cmd's
// sharder runs them, are given ten times one test's time, and the slow
// one's first pass is not cut off with the quick ones' processes still
// to print. A run that does end at its limit says so for each test it cut
// off, never that the name matched no test.
//
// What it costs when this fails: a push that changes ten of cmd's tests,
// one of them slow, is refused with "ran 0 of 2 times (none ran: the name
// matched no test)" for each quick one that passes by name, and its
// author looks for a typo that is not there.
func TestAPackagesRunsEndAtALimitForEachOfItsTests(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, "p", "p_test.go")
	var src strings.Builder
	src.WriteString("package p\n\nimport \"testing\"\n")
	names := []string{"TestSlow"}
	for i := range 9 {
		names = append(names, fmt.Sprintf("TestQuick%d", i))
	}
	for _, n := range names {
		fmt.Fprintf(&src, "\nfunc %s(t *testing.T) {}\n", n)
	}
	diff := fmt.Sprintf("+++ b/%s\n@@ -0,0 +1,%d @@\n", filepath.ToSlash(file), strings.Count(src.String(), "\n"))
	for path, body := range map[string]string{file: src.String(), filepath.Join(dir, "new-tests.diff"): diff} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pass := func(name string, secs float64, n int) []string {
		out := make([]string, 0, n)
		for range n {
			out = append(out, fmt.Sprintf(`{"Action":"pass","Package":"p","Test":%q,"Elapsed":%g}`, name, secs))
		}
		return out
	}
	// The stand-in for go test is given its deadline, and a first pass that would run past it is
	// cut there, with the slow test's process and three quick ones printed; drop never runs.
	newTestsWith := func(t *testing.T, drop string) (int, string) {
		t.Helper()
		run := func(ctx context.Context, args []string) ([]byte, error) {
			left := time.Until(func() time.Time { d, _ := ctx.Deadline(); return d }())
			if !slices.Contains(args, "-count=2") {
				var more []string
				for _, n := range names[1:] {
					if n != drop {
						more = append(more, pass(n, 0.1, 8)...)
					}
				}
				return events(more...), nil
			}
			first := pass("TestSlow", 8, 2)
			for _, n := range names[1:] {
				if n != drop {
					first = append(first, pass(n, 0.1, 2)...)
				}
			}
			// the sharded first pass takes 70 s here, ten processes four at a time: past a limit
			// of one test's two runs and its slack, within one of all ten tests' runs
			if left < 70*time.Second {
				return events(first[:2+2*3]...), errors.New("signal: killed")
			}
			return events(first...), nil
		}
		var out, errs strings.Builder
		code := newTests(t.Context(), dir, []string{"-timeout", "20s", filepath.Join(dir, "new-tests.diff")}, testDoors{run, noFleet}, &lines{w: &out}, &lines{w: &errs})
		return code, out.String() + errs.String()
	}

	code, said := newTestsWith(t, "")
	if code != 0 || !strings.Contains(said, "ok: ./"+filepath.ToSlash(filepath.Dir(file))) || strings.Contains(said, "red:") {
		t.Errorf("a slow test and nine quick ones, all passing: exit %d, want 0:\n%s", code, said)
	}
	code, said = newTestsWith(t, "TestQuick4")
	if code != 1 || !strings.Contains(said, "red: ./"+filepath.ToSlash(filepath.Dir(file))+" TestQuick4 ran 0 of 10 times (none ran") || strings.Count(said, "red:") != 1 {
		t.Errorf("a quick test that never ran: exit %d, want 1 naming it:\n%s", code, said)
	}

	limited := runsLimit(names, 2, time.Second)
	if limited != 20*time.Second {
		t.Errorf("two runs of ten tests at 1 s: %s, want 20s", limited)
	}
	var out strings.Builder
	o := &lines{w: &out}
	cutOff := fmt.Errorf("ended at its limit of 1m30s, before every run of its tests had ended (%w)", errors.New("signal: killed"))
	if judgeNew("./p", []string{"TestQuick0"}, map[string]int{"TestQuick0": slowTestRuns}, readNewRun(nil), cutOff, o) != 1 ||
		!strings.Contains(out.String(), "red: ./p TestQuick0 ran 0 of 2 times: go test ended at its limit of 1m30s") || strings.Contains(out.String(), "matched no test") {
		t.Errorf("a run cut off at its limit:\n%s", out.String())
	}
}

// The hosted run's parts together are the whole list of changed tests, each once, whatever the
// number of parts, one with nothing to run included.
//
// What it costs when this fails: a changed test runs in no part, and the drain is green without it.
func TestThePartsOfNewTestsHoldEachTestOnce(t *testing.T) {
	t.Parallel()
	tests := map[string][]string{"./a": {"TestOne", "TestTwo", "TestThree", "TestFour"}, "./b": {"TestOne"}}
	for n := 1; n <= 7; n++ {
		ran := map[string]int{}
		for k := 1; k <= n; k++ {
			p, ok := readPart(fmt.Sprintf("%d/%d", k, n))
			if !ok {
				t.Fatalf("part %d/%d is not read", k, n)
			}
			for pkg, names := range p.share(tests, nil) {
				for _, name := range names {
					ran[pkg+" "+name]++
				}
			}
		}
		if len(ran) != countTests(tests) {
			t.Errorf("%d parts run %d tests, want %d: %v", n, len(ran), countTests(tests), ran)
		}
		for name, times := range ran {
			if times != 1 {
				t.Errorf("%d parts run %s %d times", n, name, times)
			}
		}
	}
	for _, bad := range []string{"", "0/3", "4/3", "1", "a/b"} {
		if _, ok := readPart(bad); ok {
			t.Errorf("part %q is read", bad)
		}
	}
}

// A part whose share is empty says so and passes, running nothing.
//
// What it costs when this fails: a drain that changes one test is red in the other two parts.
func TestAPartWithNoTestPasses(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, "p_test.go")
	diff := filepath.Join(dir, "new-tests.diff")
	for name, body := range map[string]string{file: "package p\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {}\n", diff: "+++ b/" + file + "\n@@ -0,0 +1,5 @@\n"} {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(context.Context, []string) ([]byte, error) { return nil, errors.New("go test was run") }
	var out, errs strings.Builder
	code := newTests(t.Context(), dir, []string{"-part", "2/3", "-timeout", "60s", diff}, testDoors{run, noFleet}, &lines{w: &out}, &lines{w: &errs})
	if code != 0 || !strings.Contains(out.String(), "part 2 of 3: 0 of 1 changed tests") {
		t.Errorf("exit %d:\n%s\n%s", code, out.String(), errs.String())
	}
}

// noFleet is a machine where no fleet is live.
func noFleet() string { return "" }

// Each test whose time the budget counts is printed with its seconds over its
// runs, so the parts can later be dealt by time; a slow one has its own line
// and is not repeated.
//
// What it costs when this fails: a part runs over its budget and no log says
// which tests took the time.
func TestNewTestsSaysEachCountedTestsSeconds(t *testing.T) {
	t.Parallel()
	goTest := func(names []string, count int, _ string) ([]byte, error) {
		var out []string
		for _, n := range names {
			took := "0.25"
			if n == "TestSlow" {
				took = "30"
			}
			for range count {
				out = append(out, `{"Action":"pass","Package":"p","Test":"`+n+`","Elapsed":`+took+`}`)
			}
		}
		return events(out...), nil
	}
	var out strings.Builder
	newTestsIn("./p", []string{"TestQuick", "TestSlow"}, goTest, &lines{w: &out})
	if want := "took: ./p TestQuick 2.50 s over 10 runs\n"; !strings.Contains(out.String(), want) {
		t.Errorf("new-tests does not say %q:\n%s", want, out.String())
	}
	if strings.Contains(out.String(), "took: ./p TestSlow") {
		t.Errorf("a slow test is said twice:\n%s", out.String())
	}
}

// The parts are dealt by the seconds the table lists, the heaviest test first to
// the part with the least so far, an unlisted one counting as 1 s. A line that is
// not a package, a test and its seconds is refused.
//
// What it costs when this fails: the slow tests of a drain fall in one part,
// which runs over its budget while the others sit idle.
func TestNewTestsDealsItsPartsByTime(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, "p_test.go")
	src := "package p\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n\nfunc TestB(t *testing.T) {}\n\nfunc TestC(t *testing.T) {}\n\nfunc TestD(t *testing.T) {}\n"
	diff := filepath.Join(dir, "new-tests.diff")
	times := filepath.Join(dir, "testtimes.txt")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(file, src)
	write(diff, "+++ b/"+filepath.ToSlash(file)+"\n@@ -0,0 +1,11 @@\n")
	pkg := "./" + filepath.ToSlash(dir)
	part := func(k string) (int, string) {
		t.Helper()
		var ran string
		run := func(_ context.Context, args []string) ([]byte, error) {
			ran = args[slices.Index(args, "-run")+1]
			return nil, errors.New("not run")
		}
		var out, errs strings.Builder
		code := newTests(t.Context(), dir, []string{"-part", k, "-timeout", "60s", "-times", times, diff}, testDoors{run, noFleet}, &lines{w: &out}, &lines{w: &errs})
		if ran == "" {
			return code, errs.String()
		}
		return code, ran
	}

	write(times, "# seconds\n\n"+pkg+" TestC 10\n")
	for k, want := range map[string]string{"1/2": "^(TestC)$", "2/2": "^(TestA|TestB|TestD)$"} {
		if _, got := part(k); got != want {
			t.Errorf("part %s runs %q, want %q", k, got, want)
		}
	}
	for _, bad := range []string{pkg + " TestC", pkg + " TestC soon", pkg + " TestC -1", pkg + " TestC NaN"} {
		write(times, "# seconds\n"+bad+"\n")
		if code, got := part("1/2"); code != 2 || !strings.Contains(got, "testtimes.txt:2:") {
			t.Errorf("%q: exit %d, want 2 naming line 2:\n%s", bad, code, got)
		}
	}
}
