package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
)

// A testEvent is one line go test -json writes.
type testEvent struct {
	Action, Package, Test, Output string
	Elapsed                       float64 // seconds, on a test's or a package's pass or fail
}

// A goRun is what one go test -json stream says failed: each top-level test that failed, with its
// output and its subtests', and each package that failed with no test failing in it (a build
// error, a timeout's panic, a TestMain that exits).
type goRun struct {
	results Results
	tests   []red
	pkgs    []string
	out     map[red]*strings.Builder
}

// readRun reads a go test -json stream to its end. Each package's own lines (its ok or FAIL
// line, a build error) are written to o as they come, so the proof's log reads as go test's.
func readRun(r io.Reader, o *lines) (goRun, error) {
	got := goRun{results: newResults(), out: map[red]*strings.Builder{}}
	failedIn := map[string]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var ev testEvent
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			o.f("%s\n", sc.Text())
			continue
		}
		got.results.note(ev)
		top, _, _ := strings.Cut(ev.Test, "/")
		key := red{pkg: ev.Package, test: top}
		switch {
		case ev.Action == "build-output", ev.Test == "" && ev.Action == actionOutput:
			o.f("%s", ev.Output)
		case ev.Test == "" && ev.Action == "fail":
			if !failedIn[ev.Package] {
				got.pkgs = append(got.pkgs, ev.Package)
			}
		case ev.Test == "":
		case ev.Action == actionOutput:
			if got.out[key] == nil {
				got.out[key] = &strings.Builder{}
			}
			_, _ = got.out[key].WriteString(ev.Output) // a Builder's write never fails
		case ev.Action == "fail" && ev.Test == top && !slices.Contains(got.tests, key):
			failedIn[ev.Package] = true
			got.tests = append(got.tests, key)
		}
	}
	return got, sc.Err()
}

// goTier is the proof's go tier judged by the flakes list: every test that failed is
// printed with its output; one a row matches by its package, name and failure text is run again
// once, alone, and says "retried: <row> ok" or "retried: <row> red"; any other is "red:". It is 0
// only when nothing stays red. A test that panicked is always red, since its package stopped
// there, and so is a package that failed with no test failing.
func goTier(fs []flake, got goRun, rerun func(pkg, test string) (string, error), o *lines) int {
	code := 0
	for _, r := range got.tests {
		text := ""
		if b := got.out[r]; b != nil {
			text = b.String()
		}
		o.f("%s", text)
		if strings.HasPrefix(text, "panic: ") || strings.Contains(text, "\npanic: ") {
			o.f("red: %s %s panicked, so the tests after it in its package never ran\n", folder(r.pkg), r.test)
			code = 1
			continue
		}
		f, ok := matchFlake(fs, r.pkg, r.test, text)
		if !ok {
			o.f("red: %s %s matches no row of %s by its name and its failure text\n", folder(r.pkg), r.test, flakesFile)
			code = 1
			continue
		}
		if out, err := rerun(folder(r.pkg), r.test); err != nil {
			o.f("%sretried: %s red\n", out, f)
			code = 1
			continue
		}
		o.f("retried: %s ok\n", f)
		got.results.retriedGreen(r)
	}
	for _, p := range got.pkgs {
		o.f("red: %s failed with no test failing: a build error, a timeout or an exit\n", folder(p))
		code = 1
	}
	return code
}

// goTest runs go test -json with args from the clone and judges it by the flakes list. A go test
// that fails with nothing read failed is red: the stream says nothing it can retry. With
// --results <dir> --tree <tree> first, it writes what each package and test ended with to
// <dir>/<tree>.json, red or green; a file it cannot write is a run error.
func goTest(ctx context.Context, args []string, o, e *lines) int {
	dir, tree := "", ""
	if len(args) >= 4 && args[0] == "--results" && args[2] == "--tree" {
		dir, tree, args = args[1], args[3], args[4:]
		if !treeHash.MatchString(tree) {
			e.f("gate go: %q is not a whole tree hash\n", tree)
			return 2
		}
	}
	fs, err := readFlakes(flakesFile)
	if err != nil {
		e.f("gate go: %s: %v\n", flakesFile, err)
		return 2
	}
	c := exec.CommandContext(ctx, "go", append([]string{goTestCmd, flagJSON}, args...)...) //nolint:gosec,forbidigo // the Go tool, as clitest starts it (gate/runs.txt), with the proof's own arguments
	stdout, err := c.StdoutPipe()
	if err != nil {
		e.f("gate go: %v\n", err)
		return 2
	}
	c.Stderr = o.w
	if err := c.Start(); err != nil {
		e.f("gate go: %v\n", err)
		return 2
	}
	got, readErr := readRun(stdout, o)
	waitErr := c.Wait()
	code := goTier(fs, got, func(pkg, test string) (string, error) { return rerunAlone(ctx, pkg, test) }, o)
	if code == 0 && (waitErr != nil && len(got.tests) == 0 || readErr != nil) {
		o.f("red: go test %s: %v\n", strings.Join(args, " "), cmpErr(waitErr, readErr))
		code = 1
	}
	if dir != "" {
		got.results.Tree = tree
		path, err := writeResults(dir, got.results)
		if err != nil {
			e.f("gate go: the results for tree %s: %v\n", tree, err)
			return 2
		}
		o.f("results: %s\n", path)
	}
	return code
}

func cmpErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return fmt.Errorf("no error")
}
