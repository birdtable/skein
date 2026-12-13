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
}

func readNewRun(stream []byte) newRun {
	r := newRun{passed: map[string]int{}, failed: map[string]int{}, skipped: map[string]int{}, out: map[string]*strings.Builder{}}
	sc := bufio.NewScanner(bytes.NewReader(stream))
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var ev testEvent
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			_, _ = r.pkgOut.WriteString(sc.Text() + "\n") // a Builder's write never fails
			continue
		}
		top, _, _ := strings.Cut(ev.Test, "/")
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

// judgeNew says, for one package, whether each named test ran its runs and none failed. A name
// that never ran is red ("none ran"), since a -run pattern that matches nothing proves nothing; a
// test that skipped is said and is not red, as a test that skips on this system is not a fault.
func judgeNew(pkg string, names []string, r newRun, runErr error, o *lines) int {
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
		case r.passed[n] < newTestRuns:
			o.f("%sred: %s %s ran %d of %d times (none ran: the name matched no test, or the package failed)\n", r.pkgOut.String(), pkg, n, r.passed[n], newTestRuns)
			code = 1
		}
	}
	if code == 0 && runErr != nil && len(r.failed) == 0 {
		o.f("%sred: %s: go test: %v\n", r.pkgOut.String(), pkg, runErr)
		code = 1
	}
	if code == 0 {
		o.f("ok: %s %s, %d shuffled runs each\n", pkg, strings.Join(names, ", "), newTestRuns)
	}
	return code
}

// newTestArgs is go test's arguments for names, one package's changed tests: newTestRuns shuffled
// runs, each given perRun, so the one -timeout over them all is newTestRuns times it. A machine's
// load then slows the check without using up a time limit the ten runs share.
func newTestArgs(names []string, race bool, perRun time.Duration) []string {
	a := []string{goTestCmd, "-json", "-shuffle=on", "-count=" + strconv.Itoa(newTestRuns), "-timeout", (perRun * newTestRuns).String(), "-run", "^(" + strings.Join(names, "|") + ")$"}
	if race {
		a = append(a, "-race")
	}
	return a
}

// newTests is the new-tests member: the Test functions a branch adds or changes, read from its
// git diff -U0 against the push's base (the file the task writes), each package's run alone with
// -shuffle=on and -count=10 (and -race with -race first), every one of them past the first red,
// each run given -timeout's time.
// No test changed is green at once.
func newTests(ctx context.Context, args []string, o, e *lines) int {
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
	pkgs := slices.Sorted(maps.Keys(tests))
	code := 0
	for _, pkg := range pkgs {
		names := tests[pkg]
		a := newTestArgs(names, race, limit)
		rctx, cancel := context.WithTimeout(ctx, limit*newTestRuns+30*time.Second)
		stream, runErr := exec.CommandContext(rctx, "go", append(a, pkg)...).Output() //nolint:gosec,forbidigo // the Go tool, as gate go starts it (gate/runs.txt), over the branch's own tests
		cancel()
		if judgeNew(pkg, names, readNewRun(stream), runErr, o) != 0 {
			code = 1
		}
	}
	return code
}
