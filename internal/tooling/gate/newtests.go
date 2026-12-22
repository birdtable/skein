package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"math"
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

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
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
// branch's side. A hunk that only renamed identifiers, the same rename in at least two hunks of
// the diff, touches no span (renameOnly): a callee's new name is no change to the tests that call it.
func changedSpans(diff string) map[string][]span {
	hunks := readHunks(diff)
	renamed := renameOnly(hunks)
	out := map[string][]span{}
	for i, h := range hunks {
		switch {
		case renamed[i]:
		case h.count == 0:
			out[h.file] = append(out[h.file], span{lo: h.start, hi: h.start + 1, gap: true})
		default:
			out[h.file] = append(out[h.file], span{lo: h.start, hi: h.start + h.count - 1})
		}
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
	// package's own runs', its wall time: go test's Elapsed. A test's leaves out its parallel
	// subtests, so a run of it takes at least its longest subtest's.
	took, longest map[string]float64
	pkgTook       float64
}

func readNewRun(stream []byte) newRun {
	r := newRun{passed: map[string]int{}, failed: map[string]int{}, skipped: map[string]int{}, out: map[string]*strings.Builder{},
		took: map[string]float64{}, longest: map[string]float64{}}
	below := map[string]float64{} // the longest subtest of each test's run now read
	sc := bufio.NewScanner(bytes.NewReader(stream))
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var ev testEvent
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			_, _ = r.pkgOut.WriteString(sc.Text() + "\n") // a Builder's write never fails
			continue
		}
		top, _, _ := strings.Cut(ev.Test, "/")
		if ev.Action == "pass" || ev.Action == statusFail {
			switch ev.Test {
			case "":
				r.pkgTook += ev.Elapsed
			case top:
				took := max(ev.Elapsed, below[top])
				delete(below, top)
				r.took[top] += took
				r.longest[top] = max(r.longest[top], took)
			default:
				below[top] = max(below[top], ev.Elapsed)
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
		case r.passed[n] < want[n] && runErr != nil:
			o.f("%sred: %s %s ran %d of %d times: go test %v\n", r.pkgOut.String(), pkg, n, r.passed[n], want[n], runErr)
			code = 1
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

// A part is one of the hosted run's jobs side by side, k of n. The zero value is the whole list.
type part struct{ k, n int }

// share is the part's tests, dealt by the seconds times lists, one not listed counting as
// unlisted: the heaviest first, each to the part with the least time so far, then the fewest
// tests, then the first, so the n parts hold each test exactly once. With nothing listed the
// tests, sorted by package and then name, are dealt in turn.
func (p part) share(tests map[string][]string, times map[testID]float64) map[string][]string {
	if p.n == 0 {
		return tests
	}
	var all []testID
	for pkg, names := range tests {
		for _, name := range names {
			all = append(all, testID{pkg, name})
		}
	}
	secs := func(t testID) float64 {
		if s, ok := times[t]; ok {
			return s
		}
		return unlisted
	}
	slices.SortFunc(all, func(a, b testID) int {
		return cmp.Or(cmp.Compare(secs(b), secs(a)), cmp.Compare(a.pkg, b.pkg), cmp.Compare(a.name, b.name))
	})
	load, held, out := make([]float64, p.n), make([]int, p.n), map[string][]string{}
	for _, t := range all {
		k := 0
		for i := range load {
			if cmp.Or(cmp.Compare(load[i], load[k]), cmp.Compare(held[i], held[k])) < 0 {
				k = i
			}
		}
		load[k] += secs(t)
		held[k]++
		if k == p.k-1 {
			out[t.pkg] = append(out[t.pkg], t.name)
		}
	}
	for _, names := range out {
		slices.Sort(names)
	}
	return out
}

// A testID is one test: its package as ./folder and its name.
type testID struct{ pkg, name string }

// unlisted is the seconds a test the times file does not list is dealt as.
const unlisted = 1.0

// readTimes reads the times file, a test a line: its package, its name and the seconds new-tests
// said it took; blank lines and # lines are comments. No file named, or none there, lists no test.
func readTimes(file string) (map[testID]float64, error) {
	if file == "" {
		return nil, nil
	}
	body, err := os.ReadFile(file) //nolint:gosec // the table the Taskfile names
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	times, n := map[testID]float64{}, 0
	for line := range strings.Lines(string(body)) {
		n++
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		s := -1.0
		if len(f) == 3 {
			if v, err := strconv.ParseFloat(f[2], 64); err == nil {
				s = v
			}
		}
		if !(s >= 0) || math.IsInf(s, 1) {
			return nil, fmt.Errorf("%s:%d: want <package> <test> <seconds>, got %q", file, n, strings.TrimSpace(line))
		}
		times[testID{f[0], f[1]}] = s
	}
	return times, nil
}

// readPart reads "k/n", k from 1 to n.
func readPart(s string) (part, bool) {
	ks, ns, _ := strings.Cut(s, "/")
	k, kerr := strconv.Atoi(ks)
	n, nerr := strconv.Atoi(ns)
	return part{k, n}, kerr == nil && nerr == nil && k >= 1 && k <= n
}

// testDoors is what new-tests asks of the machine: a go test run's stream, and
// why a fleet counts as live here, "" where none does.
type testDoors struct {
	run  goStream
	live func() string
}

// touched is the tests the diff at file adds or changes, by package.
func touched(file string) (map[string][]string, error) {
	diff, err := os.ReadFile(file) //nolint:gosec // the diff the task wrote, named by the Taskfile
	if err != nil {
		return nil, err
	}
	return touchedTests(changedSpans(string(diff)), os.ReadFile)
}

// newTests is the new-tests member: the Test functions a branch adds or changes, read from its
// git diff -U0 against the push's base (the file the task writes), each package's run alone with
// -shuffle=on (and -race with -race first), every one of them past the first red. Each package's
// tests run twice, and those whose runs were each under slowTest eight times more, ten in all; a
// slow one is said, with its time and its two runs, and that time, no more than its package's run
// took, is left out of the member's own: its start, in out, moves on by it. Its budget is its row
// in the budgets file for each head the push carries (-heads, a drain's merges), written to out
// as the row hatch budget judges it by. No test changed is green at once, and so is a part (-part
// k/n) whose share holds none. Beside a live fleet (doors.live says why) the
// packages that run Engines are left out, said, and written to newTestsLeft.
func newTests(ctx context.Context, out string, args []string, doors testDoors, o, e *lines) int {
	a, ok := newTestsArgs(args)
	if !ok {
		e.f("usage: gate new-tests [-race] [-part <k>/<n>] -timeout <duration above zero> [-budgets <file>] [-heads <count>] [-times <file>] <diff>\n")
		return 2
	}
	of := ""
	if a.budgets != "" {
		bs, err := gatefile.Budgets(a.budgets)
		if err != nil {
			e.f("gate new-tests: %v\n", err)
			return 2
		}
		if b, ok := bs["new-tests"]; ok {
			limit := b.Limit * float64(a.heads)
			of = fmt.Sprintf(" of %ss (%s)", strconv.FormatFloat(limit, 'f', -1, 64), headsSaid(a.heads))
			if err := limitOn(out, headsRow(limit, b.Limit, a.heads)); err != nil {
				e.f("gate new-tests: its limit: %v\n", err)
				return 2
			}
		}
	}
	tests, err := touched(a.diff)
	if err != nil {
		e.f("gate new-tests: %v\n", err)
		return 2
	}
	if len(tests) == 0 {
		o.f("new-tests: no test changed\n")
		return 0
	}
	if a.part.n > 0 {
		all := countTests(tests)
		times, err := readTimes(a.times)
		if err != nil {
			e.f("gate new-tests: the tests' times: %v\n", err)
			return 2
		}
		tests = a.part.share(tests, times)
		o.f("new-tests: part %d of %d: %d of %d changed tests\n", a.part.k, a.part.n, countTests(tests), all)
		if len(tests) == 0 {
			return 0
		}
	}
	if err := leaveEngines(out, tests, doors.live, o); err != nil {
		e.f("gate new-tests: what it left out: %v\n", err)
		return 2
	}
	goTest := func(names []string, count int, pkg string) ([]byte, error) {
		most := runsLimit(names, count, a.limit) + 30*time.Second
		rctx, cancel := context.WithTimeout(ctx, most)
		defer cancel()
		stream, err := doors.run(rctx, append(newTestArgs(names, count, a.race, a.limit), pkg))
		if err != nil && errors.Is(rctx.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("ended at its limit of %s, before every run of its tests had ended (%w)", most, err)
		}
		return stream, err
	}
	code, began := 0, time.Now()
	var left, quick float64
	for _, pkg := range slices.Sorted(maps.Keys(tests)) {
		red, slow, fast := newTestsIn(pkg, tests[pkg], goTest, o)
		code, left, quick = max(code, red), left+slow, quick+fast
	}
	if left >= 1 {
		o.f("new-tests: %d s of slow tests left out of its budget\n", int64(left))
	}
	o.f("new-tests: tests %.0fs%s; wall %.0fs (builds and warm-up)\n", quick, of, time.Since(began).Seconds())
	judgeOn(out, quick, e)
	return code
}

// leaveEngines takes out of tests the packages that run Engines, where a
// fleet is live, and says which.
func leaveEngines(out string, tests map[string][]string, live func() string, o *lines) error {
	var bound []string
	for _, pkg := range slices.Sorted(maps.Keys(tests)) {
		if runsEngines(pkg) {
			bound = append(bound, pkg)
		}
	}
	if len(bound) == 0 {
		return nil
	}
	why := live()
	if why == "" {
		return nil
	}
	var said strings.Builder
	for _, pkg := range bound {
		fmt.Fprintf(&said, "new-tests: left out %s %s: %s; the drain's hosted run runs them\n", pkg, strings.Join(tests[pkg], ", "), why)
		delete(tests, pkg)
	}
	o.f("%s", said.String())
	return writeIn(out, newTestsLeft, said.String())
}

func countTests(tests map[string][]string) int {
	n := 0
	for _, names := range tests {
		n += len(names)
	}
	return n
}

// newTestsLimit is the file, in out, that holds new-tests' budget row as hatch budget judges it:
// the budgets file's row times the heads the push carries.
const newTestsLimit = "new-tests.limit.yaml"

// limitOn writes row to newTestsLimit in out, where the member started (a run by hand has no start
// there, and nothing judges it).
func limitOn(out, row string) error {
	if _, ok := readIn(out, "new-tests.start"); !ok {
		return nil
	}
	return writeIn(out, newTestsLimit, row)
}

// headsRow is a budgets file of new-tests' one row, limit, each head's share times heads.
func headsRow(limit, each float64, heads int) string {
	return fmt.Sprintf("format: 1\nbudgets:\n  - {id: new-tests, limit: %s, reason: \"%s s a head, %s\"}\n",
		strconv.FormatFloat(limit, 'f', -1, 64), strconv.FormatFloat(each, 'f', -1, 64), headsSaid(heads))
}

func headsSaid(n int) string {
	if n == 1 {
		return "1 head"
	}
	return strconv.Itoa(n) + " heads"
}

// newTestsWords is what new-tests' words say: its runs, its part, the budgets file, the heads the push
// carries and the diff.
type newTestsWords struct {
	race          bool
	limit         time.Duration
	budgets, diff string
	times         string
	heads         int
	part          part
}

// newTestsArgs reads new-tests' words: -race, then -part and k/n, then -timeout and its duration, then -budgets and
// its file, then -heads and its count, then -times and its file, then the diff; and false for any other words. A count
// under 1, a branch with no merge on it, is 1: one head, the branch's own.
func newTestsArgs(args []string) (newTestsWords, bool) {
	w := newTestsWords{heads: 1}
	if len(args) > 0 && args[0] == "-race" {
		w.race, args = true, args[1:]
	}
	if len(args) > 1 && args[0] == "-part" {
		p, ok := readPart(args[1])
		if !ok {
			return w, false
		}
		w.part, args = p, args[2:]
	}
	if len(args) < 3 || args[0] != "-timeout" {
		return w, false
	}
	limit, err := time.ParseDuration(args[1])
	if err != nil || limit <= 0 {
		return w, false
	}
	w.limit, args = limit, args[2:]
	if len(args) > 2 && args[0] == "-budgets" && args[1] != "" {
		w.budgets, args = args[1], args[2:]
	}
	if len(args) > 2 && args[0] == "-heads" {
		n, err := strconv.Atoi(args[1])
		if err != nil {
			return w, false
		}
		w.heads, args = max(n, 1), args[2:]
	}
	if len(args) > 2 && args[0] == "-times" {
		w.times, args = args[1], args[2:]
	}
	if len(args) != 1 {
		return w, false
	}
	w.diff = args[0]
	return w, true
}

// newTestArgs is go test's arguments for count shuffled runs of names, one package's changed
// tests, each test's run given perRun, so the one -timeout over them is runsLimit's: a machine's
// load then slows the check without using up a time limit the runs share.
func newTestArgs(names []string, count int, race bool, perRun time.Duration) []string {
	a := []string{goTestCmd, "-json", "-shuffle=on", "-count=" + strconv.Itoa(count), "-timeout", runsLimit(names, count, perRun).String(), "-run", "^(" + strings.Join(names, "|") + ")$"}
	if race {
		a = append(a, "-race")
	}
	return a
}

// runsLimit is the time count runs of each of names are given, perRun each: a package with ten
// changed tests, or one whose TestMain runs each in a process of its own as internal/cli/cmd's
// sharder does, has ten times the time of one, and no test is cut off by its neighbours' runs.
func runsLimit(names []string, count int, perRun time.Duration) time.Duration {
	return perRun * time.Duration(count*max(1, len(names)))
}

// newTestsIn runs one package's changed tests, names, through goTest: each twice, then the quick
// ones eight times more. It is that package's verdict, the seconds of its slow tests, no more
// than its first run took, and the seconds of its quick ones over all their runs.
func newTestsIn(pkg string, names []string, goTest func([]string, int, string) ([]byte, error), o *lines) (int, float64, float64) {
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
	all := readNewRun(stream)
	var quick float64
	for _, n := range fast {
		quick += all.took[n]
		o.f("took: %s %s %.2f s over %d runs\n", pkg, n, all.took[n], want[n])
	}
	return judgeNew(pkg, names, want, all, runErr, o), min(slow, first.pkgTook), quick
}

// judgeOn sets new-tests' start, in out, quick seconds before now, the time its quick tests took
// as go test reports each run, so its budget judges those alone: not the package builds, not what
// a TestMain does before m.Run, not the slow tests. With no start there (a run by hand), it does
// nothing.
func judgeOn(out string, quick float64, e *lines) {
	if _, ok := readIn(out, "new-tests.start"); !ok {
		return
	}
	at := time.Now().Unix() - int64(math.Round(quick))
	if err := writeIn(out, "new-tests.start", strconv.FormatInt(at, 10)+"\n"); err != nil {
		e.f("gate new-tests: its start: %v\n", err) // the budget then judges the whole time
	}
}
