package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// newTestRuns is how many times the new-tests member runs each test a branch adds or changes, in
// a shuffled order: a test that leans on another's state, or on its own from an earlier run, fails
// on the push and not first in the drain's hosted run.
const newTestRuns = 10

// slowTestRuns is how many times it runs a slow test, one whose run took longer than slowTest, an
// acceptance case that runs the binary: two runs still shuffle it among its package's and run it
// after itself, and ten of 30 s each are five minutes of a push. Its runs are the first two every
// test has, so a slow test costs no run more, and their time is left out of new-tests' budget and
// said, so the budget's 20 s holds the tests that are cheap to repeat.
const (
	slowTestRuns = 2
	slowTest     = 5 * time.Second
)

const goTestCmd = "test"

// A span is the lines of a test file a diff touched: the lines a hunk added (lo to hi), or, for a
// hunk that only removed lines, the gap between line lo and line hi = lo+1 it left.
type span struct {
	lo, hi int
	gap    bool
}

var hunkHead = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)

// changedSpans reads git diff -U0's output: for each test file, the spans its hunks touch on the
// branch's side.
func changedSpans(diff string) map[string][]span {
	out := map[string][]span{}
	file := ""
	for line := range strings.Lines(diff) {
		line = strings.TrimRight(line, "\n")
		if name, ok := strings.CutPrefix(line, "+++ "); ok {
			file = ""
			if name, ok = strings.CutPrefix(name, "b/"); ok && strings.HasSuffix(name, "_test.go") {
				file = name
			}
			continue
		}
		m := hunkHead.FindStringSubmatch(line)
		if file == "" || m == nil {
			continue
		}
		start, _ := strconv.Atoi(m[1]) //nolint:errcheck // the pattern holds digits alone
		count := 1
		if m[2] != "" {
			count, _ = strconv.Atoi(m[2]) //nolint:errcheck // the pattern holds digits alone
		}
		if count == 0 {
			out[file] = append(out[file], span{lo: start, hi: start + 1, gap: true})
			continue
		}
		out[file] = append(out[file], span{lo: start, hi: start + count - 1})
	}
	return out
}

// touchedTests is each package's tests, by name, whose own lines a span meets: a Test function
// whose declaration, doc comment included, holds a changed line, or a removal inside it. A test
// file this system does not build (its name or a build line) is left out, since go test here
// would run none of it. Packages are the folders, as ./folder, in order.
func touchedTests(spans map[string][]span, read func(string) ([]byte, error)) (map[string][]string, error) {
	out := map[string][]string{}
	for file, ss := range spans {
		if slices.Contains(strings.Split(path.Dir(file), "/"), "testdata") {
			continue
		}
		names, err := touchedIn(file, ss, read)
		if err != nil {
			return nil, err
		}
		if len(names) > 0 {
			pkg := "./" + path.Dir(file)
			out[pkg] = slices.Compact(slices.Sorted(slices.Values(append(out[pkg], names...))))
		}
	}
	return out, nil
}

// touchedIn is one test file's tests whose lines a span meets, none where this system does not
// build the file.
func touchedIn(file string, ss []span, read func(string) ([]byte, error)) ([]string, error) {
	src, err := read(file)
	if err != nil {
		return nil, err
	}
	if ok, err := builtHere(file, src); err != nil || !ok {
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		return nil, nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !isTest(fn) {
			continue
		}
		first := fn.Pos()
		if fn.Doc != nil {
			first = fn.Doc.Pos()
		}
		lo, hi := fset.Position(first).Line, fset.Position(fn.End()).Line
		if slices.ContainsFunc(ss, func(s span) bool { return meets(s, lo, hi) }) {
			names = append(names, fn.Name.Name)
		}
	}
	return names, nil
}

func meets(s span, lo, hi int) bool {
	if s.gap {
		return lo <= s.lo && s.hi <= hi
	}
	return s.lo <= hi && s.hi >= lo
}

// isTest is go test's own rule: TestXxx, where Xxx does not start with a lower-case letter, taking
// one *testing.T.
func isTest(fn *ast.FuncDecl) bool {
	rest, ok := strings.CutPrefix(fn.Name.Name, "Test")
	if !ok || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 || fn.Type.TypeParams != nil {
		return false
	}
	if r, _ := utf8.DecodeRuneInString(rest); rest != "" && unicode.IsLower(r) {
		return false
	}
	star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "T"
}

func builtHere(file string, src []byte) (bool, error) {
	ctx := build.Default
	ctx.OpenFile = func(string) (r io.ReadCloser, err error) { return io.NopCloser(bytes.NewReader(src)), nil }
	return ctx.MatchFile(path.Dir(file), path.Base(file))
}

// A newRun is what one package's run says of the tests it was given: how many times each passed,
// failed and skipped, and the failing ones' output.
type newRun struct {
	passed, failed, skipped map[string]int
	out                     map[string]*strings.Builder
	pkgOut                  strings.Builder
	// took is each test's seconds over its runs, longest its longest run's, and pkgTook the
	// package's own runs', its wall time: go test's Elapsed.
	took, longest map[string]float64
	pkgTook       float64
}

func readNewRun(stream []byte) newRun {
	r := newRun{passed: map[string]int{}, failed: map[string]int{}, skipped: map[string]int{}, out: map[string]*strings.Builder{},
		took: map[string]float64{}, longest: map[string]float64{}}
	sc := bufio.NewScanner(bytes.NewReader(stream))
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var ev testEvent
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			_, _ = r.pkgOut.WriteString(sc.Text() + "\n") // a Builder's write never fails
			continue
		}
		top, _, _ := strings.Cut(ev.Test, "/")
		if ev.Test == top && (ev.Action == "pass" || ev.Action == statusFail) {
			if ev.Test == "" {
				r.pkgTook += ev.Elapsed
			} else {
				r.took[top] += ev.Elapsed
				r.longest[top] = max(r.longest[top], ev.Elapsed)
			}
		}
		switch {
		case ev.Test == "" && (ev.Action == actionOutput || ev.Action == "build-output"):
			_, _ = r.pkgOut.WriteString(ev.Output) // a Builder's write never fails
		case ev.Test == "":
		case ev.Action == actionOutput:
			if r.out[top] == nil {
				r.out[top] = &strings.Builder{}
			}
			_, _ = r.out[top].WriteString(ev.Output) // a Builder's write never fails
		case ev.Test != top:
		case ev.Action == "pass":
			r.passed[top]++
		case ev.Action == statusFail:
			r.failed[top]++
		case ev.Action == "skip":
			r.skipped[top]++
		}
	}
	return r
}

// judgeNew says, for one package, whether each named test ran its runs, want[n] for n, and none
// failed. A name that never ran is red ("none ran"), since a -run pattern that matches nothing
// proves nothing; a test that skipped is said and is not red, as a test that skips on this system
// is not a fault.
func judgeNew(pkg string, names []string, want map[string]int, r newRun, runErr error, o *lines) int {
	code := 0
	for _, n := range names {
		switch {
		case r.failed[n] > 0:
			if b := r.out[n]; b != nil {
				o.f("%s", b.String())
			}
			o.f("red: %s %s failed %d of %d shuffled runs\n", pkg, n, r.failed[n], r.failed[n]+r.passed[n])
			code = 1
		case r.passed[n] == 0 && r.skipped[n] > 0:
			o.f("skipped: %s %s skipped on this system\n", pkg, n)
		case r.passed[n] < want[n]:
			o.f("%sred: %s %s ran %d of %d times (none ran: the name matched no test, or the package failed)\n", r.pkgOut.String(), pkg, n, r.passed[n], want[n])
			code = 1
		}
	}
	if code == 0 && runErr != nil && len(r.failed) == 0 {
		o.f("%sred: %s: go test: %v\n", r.pkgOut.String(), pkg, runErr)
		code = 1
	}
	if code == 0 {
		o.f("ok: %s %s\n", pkg, runsSaid(names, want))
	}
	return code
}

// runsSaid is the tests' names with how many shuffled runs each had.
func runsSaid(names []string, want map[string]int) string {
	if slices.IndexFunc(names, func(n string) bool { return want[n] != want[names[0]] }) < 0 {
		return fmt.Sprintf("%s, %d shuffled runs each", strings.Join(names, ", "), want[names[0]])
	}
	said := make([]string, len(names))
	for i, n := range names {
		said[i] = fmt.Sprintf("%s %d", n, want[n])
	}
	return strings.Join(said, ", ") + " shuffled runs"
}

// A goStream runs go with args and hands back what it wrote to its standard output, go test's
// -json stream.
type goStream func(ctx context.Context, args []string) ([]byte, error)

func goTestStream(ctx context.Context, args []string) ([]byte, error) {
	return exec.CommandContext(ctx, "go", args...).Output() //nolint:gosec,forbidigo // the Go tool, as gate go starts it (gate/runs.txt), over the branch's own tests
}

// newTests is the new-tests member: the Test functions a branch adds or changes, read from its
// git diff -U0 against the push's base (the file the task writes), each package's run alone with
// -shuffle=on (and -race with -race first), every one of them past the first red. Each package's
// tests run twice, and those whose runs were each under slowTest eight times more, ten in all; a
// slow one is said, with its time and its two runs, and that time, no more than its package's run
// took, is left out of the member's own: its start, in out, moves on by it. No test changed is
// green at once.
func newTests(ctx context.Context, out string, args []string, run goStream, o, e *lines) int {
	race := false
	if len(args) > 0 && args[0] == "-race" {
		race, args = true, args[1:]
	}
	if len(args) != 3 || args[0] != "-timeout" {
		e.f("usage: gate new-tests [-race] -timeout <duration> <diff>\n")
		return 2
	}
	limit, err := time.ParseDuration(args[1])
	if err != nil || limit <= 0 {
		e.f("gate new-tests: -timeout %q is not a duration above zero\n", args[1])
		return 2
	}
	diff, err := os.ReadFile(args[2]) //nolint:gosec // the diff the task wrote in its own output folder
	if err != nil {
		e.f("gate new-tests: %v\n", err)
		return 2
	}
	tests, err := touchedTests(changedSpans(string(diff)), os.ReadFile)
	if err != nil {
		e.f("gate new-tests: %v\n", err)
		return 2
	}
	if len(tests) == 0 {
		o.f("new-tests: no test changed\n")
		return 0
	}
	goTest := func(names []string, count int, pkg string) ([]byte, error) {
		a := []string{goTestCmd, "-json", "-shuffle=on", "-count=" + strconv.Itoa(count), "-timeout", limit.String(), "-run", "^(" + strings.Join(names, "|") + ")$"}
		if race {
			a = append(a, "-race")
		}
		rctx, cancel := context.WithTimeout(ctx, limit+30*time.Second)
		defer cancel()
		return run(rctx, append(a, pkg))
	}
	code := 0
	var left float64
	for _, pkg := range slices.Sorted(maps.Keys(tests)) {
		red, slow := newTestsIn(pkg, tests[pkg], goTest, o)
		code, left = max(code, red), left+slow
	}
	if left >= 1 {
		leaveOut(out, int64(left), o, e)
	}
	return code
}

// newTestsIn runs one package's changed tests, names, through goTest: each twice, then the quick
// ones eight times more. It is that package's verdict and the seconds of its slow tests, no more
// than its first run took.
func newTestsIn(pkg string, names []string, goTest func([]string, int, string) ([]byte, error), o *lines) (int, float64) {
	stream, runErr := goTest(names, slowTestRuns, pkg)
	first := readNewRun(stream)
	want := map[string]int{}
	var fast []string
	var slow float64
	for _, n := range names {
		if first.longest[n] > slowTest.Seconds() {
			want[n] = slowTestRuns
			slow += first.took[n]
			o.f("slow: %s %s took %.0f s a run, over %.0f s: %d shuffled runs, not %d, and new-tests' budget leaves them out\n",
				pkg, n, first.longest[n], slowTest.Seconds(), slowTestRuns, newTestRuns)
			continue
		}
		want[n] = newTestRuns
		fast = append(fast, n)
	}
	if runErr == nil && len(fast) > 0 {
		more, err := goTest(fast, newTestRuns-slowTestRuns, pkg)
		stream, runErr = append(stream, more...), err
	} else {
		for _, n := range fast {
			want[n] = slowTestRuns // the first runs failed: the rest are not run
		}
	}
	return judgeNew(pkg, names, want, readNewRun(stream), runErr, o), min(slow, first.pkgTook)
}

// leaveOut moves new-tests' start, in out, on by secs, the slow tests' time, so its budget judges
// the rest, and says so. With no start there (a run by hand), it only says.
func leaveOut(out string, secs int64, o, e *lines) {
	o.f("new-tests: %d s of slow tests left out of its budget\n", secs)
	s, ok := readIn(out, "new-tests.start")
	if !ok {
		return
	}
	at, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err == nil {
		err = writeIn(out, "new-tests.start", strconv.FormatInt(at+secs, 10)+"\n")
	}
	if err != nil {
		e.f("gate new-tests: its start: %v\n", err) // the budget then judges the whole time
	}
}
