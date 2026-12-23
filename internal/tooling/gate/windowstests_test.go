package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// winRun is windows-tests over a list, with a go test that hands each package to do.
func winRun(t *testing.T, list, named, before string, do func(pkg string, w io.Writer) error) (code int, said string, calls [][]string) {
	t.Helper()
	dir := isolate.TempDir(t)
	file, events := filepath.Join(dir, "windows.txt"), filepath.Join(dir, "events.json")
	for p, s := range map[string]string{file: list, events: before} {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	run := func(_ context.Context, args []string, w, _ io.Writer) error {
		calls = append(calls, args)
		return do(args[len(args)-1], w)
	}
	code = windowsTestsArgs(t.Context(), []string{"-events", events, "-packages", named, "-limit", "7m0s", file}, run, &lines{w: &out}, &lines{w: &out})
	return code, out.String(), calls
}

// winEnds writes the events of a package whose run ended with action.
func winEnds(w io.Writer, pkg, action string) error {
	p := module + strings.TrimPrefix(pkg, "./")
	_, err := fmt.Fprintf(w, "{\"Action\":\"start\",\"Package\":%q}\n{\"Action\":\"pass\",\"Package\":%q,\"Test\":\"TestX\"}\n{\"Action\":%q,\"Package\":%q}\n", p, p, action, p)
	return err
}

// A row whose package never ran, or was cut off, is red and named, though every go test said 0 and
// an earlier run left that package's pass in the same file.
//
// What it costs when this fails: test-counts judges the events alone, so a package that dropped out
// of the loop reads as green on Windows, where nothing else tests it.
func TestAWindowsRowThatNeverRanIsRed(t *testing.T) {
	t.Parallel()
	const list = "# a comment\n60 ./internal/a\n90 ./internal/b\n60 ./internal/c\n"
	var before bytes.Buffer
	if err := winEnds(&before, "./internal/b", "pass"); err != nil {
		t.Fatal(err)
	}
	code, said, _ := winRun(t, list, "", before.String(), func(pkg string, w io.Writer) error {
		switch pkg {
		case "./internal/b":
			return nil // never started: no event
		case "./internal/c":
			_, err := fmt.Fprintf(w, "{\"Action\":\"start\",\"Package\":%q}\n", module+"internal/c")
			return err
		}
		return winEnds(w, pkg, "pass")
	})
	if code != 1 || !strings.Contains(said, "red: ./internal/b has no result") || !strings.Contains(said, "red: ./internal/c has no result") ||
		strings.Contains(said, "red: ./internal/a") || !strings.Contains(said, "1 of 3 packages have a result") {
		t.Errorf("exit %d, want 1 naming b and c alone:\n%s", code, said)
	}
}

// Each row is a go test of its own under its own limit, uncached, past a red one; packages the run
// names take the list's place, under the run's limit.
func TestTheWindowsRowsRunEachUnderItsLimit(t *testing.T) {
	t.Parallel()
	const list = "60 ./internal/a\r\n90 ./internal/b\r\n"
	pass := func(pkg string, w io.Writer) error { return winEnds(w, pkg, "pass") }
	code, said, calls := winRun(t, list, "", "", pass)
	want := [][]string{
		{"test", "-json", "-count=1", "-shuffle=on", "-timeout", "1m0s", "./internal/a"},
		{"test", "-json", "-count=1", "-shuffle=on", "-timeout", "1m30s", "./internal/b"},
	}
	if code != 0 || !slices.EqualFunc(calls, want, slices.Equal) {
		t.Errorf("exit %d, ran %q, want 0 and %q:\n%s", code, calls, want, said)
	}
	code, said, calls = winRun(t, list, " ./internal/x\n./internal/y ", "", pass)
	if code != 0 || len(calls) != 2 || calls[0][5] != "7m0s" || calls[0][6] != "./internal/x" || calls[1][6] != "./internal/y" {
		t.Errorf("named packages: exit %d, ran %q:\n%s", code, calls, said)
	}
	code, said, calls = winRun(t, list, "", "", func(pkg string, w io.Writer) error {
		if pkg == "./internal/a" {
			return errors.Join(winEnds(w, pkg, "fail"), errors.New("exit status 1"))
		}
		return winEnds(w, pkg, "pass")
	})
	if code != 1 || len(calls) != 2 || !strings.Contains(said, "red: ./internal/a: go test: exit status 1") {
		t.Errorf("a red row: exit %d, ran %q, want 1 and both:\n%s", code, calls, said)
	}
}

// A list that cannot be read whole starts nothing: no row, a row that is not a limit and one
// package, a pattern, or a package twice.
func TestAWindowsListThatIsNotWholeStartsNothing(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ list, named string }{
		"no row":            {list: "# none\n\n"},
		"no limit":          {list: "./internal/a\n"},
		"no package":        {list: "60\n"},
		"a zero limit":      {list: "0 ./internal/a\n"},
		"three fields":      {list: "60 ./internal/a ./internal/b\n"},
		"a good row, a bad": {list: "60 ./internal/a\n60 internal/b\n"},
		"a pattern":         {list: "60 ./internal/...\n"},
		"out of the tree":   {list: "60 ./../a\n"},
		"twice":             {list: "60 ./internal/a\n90 ./internal/a\n"},
		"a named pattern":   {list: "60 ./internal/a\n", named: "./..."},
		"a named flag":      {list: "60 ./internal/a\n", named: "./internal/a -run=X"},
		"a second spelling": {list: "60 ./internal/a\n60 ./internal/a/\n"},
	} {
		code, said, calls := winRun(t, c.list, c.named, "", func(string, io.Writer) error { return nil })
		if code != 1 || len(calls) != 0 || said == "" {
			t.Errorf("%s: exit %d after %d go tests, want 1, none and a reason: %q", name, code, len(calls), said)
		}
	}
}
