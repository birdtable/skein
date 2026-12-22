package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"
)

// A winRow is one package windows-tests runs and the time its go test may take.
type winRow struct {
	pkg   string
	limit time.Duration
}

var (
	winLine = regexp.MustCompile(`^([1-9][0-9]{0,4}) (\S+)$`)
	winPkg  = regexp.MustCompile(`^\./[A-Za-z0-9_./-]+$`)
)

// onePackage says whether p names one package of this tree by its folder: no pattern, whose
// packages could not be told apart from ones that never ran, and one spelling of each folder.
func onePackage(p string) bool {
	return winPkg.MatchString(p) && !strings.Contains(p, "...") && "./"+path.Clean(p) == p && !strings.HasPrefix(p, "./..")
}

// winRows is what a run tests: the packages named, each under limit, or every row of list where
// none is. No row, a row that is not a limit and a package, and a package twice are errors.
func winRows(list, named string, limit time.Duration) ([]winRow, error) {
	var rows []winRow
	if names := strings.Fields(named); len(names) > 0 {
		for _, p := range names {
			rows = append(rows, winRow{p, limit})
		}
	} else {
		for i, l := range strings.Split(list, "\n") {
			l = strings.TrimSuffix(l, "\r")
			if l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			m := winLine.FindStringSubmatch(l)
			if m == nil {
				return nil, fmt.Errorf("line %d is not a limit in seconds and a ./ package: %q", i+1, l)
			}
			d, err := time.ParseDuration(m[1] + "s")
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", i+1, err)
			}
			rows = append(rows, winRow{m[2], d})
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("no package to test: the list has no row and the run names none")
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if !onePackage(r.pkg) {
			return nil, fmt.Errorf("%q does not name one package as ./folder", r.pkg)
		}
		if seen[r.pkg] {
			return nil, fmt.Errorf("%s is named twice", r.pkg)
		}
		seen[r.pkg] = true
	}
	return rows, nil
}

// A goAppend runs go with args and writes its standard output, go test's -json stream, to w.
type goAppend func(ctx context.Context, args []string, w, stderr io.Writer) error

func goTestAppend(ctx context.Context, args []string, w, stderr io.Writer) error {
	c := exec.CommandContext(ctx, "go", args...) //nolint:gosec,forbidigo // the Go tool, as gate go starts it (gate/runs.txt), over the packages of gate/windows.txt
	c.Stdout, c.Stderr = w, stderr
	return c.Run()
}

// ended is how each package's run ended in a go test -json stream, by folder: pass, fail or skip,
// the event that names no test. A package that never started, or was cut off, is not in it.
func ended(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	d := json.NewDecoder(r)
	for {
		var ev testEvent
		if err := d.Decode(&ev); err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return out, err
		}
		if ev.Test == "" && ev.Package != "" && (ev.Action == statusPass || ev.Action == statusFail || ev.Action == statusSkip) {
			out["./"+folder(ev.Package)] = ev.Action
		}
	}
}

// windowsTests is task windows-tests: one go test for each row, so a package that hangs ends at
// its own limit and the rest run, every one past the first red. Their events are appended to the
// file at events, which birdtable/ci's test-counts judges: a failed test, a skipped one and a
// package with no passing test. What it cannot see is a package that is in no event, so this reads
// back what the run added and is red naming each package with no result of its own.
func windowsTests(ctx context.Context, rows []winRow, events string, run goAppend, o, e *lines) (code int) {
	f, err := os.OpenFile(events, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600) //nolint:gosec // the events file the task names
	if err != nil {
		e.f("gate windows-tests: %v\n", err)
		return 1
	}
	defer func() {
		if err := f.Close(); err != nil {
			e.f("gate windows-tests: %v\n", err)
			code = 1
		}
	}()
	from, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		e.f("gate windows-tests: %v\n", err)
		return 1
	}
	for _, r := range rows {
		o.f("go test %s, at most %s\n", r.pkg, r.limit)
		// -count=1: go would replay an earlier pass from its cache, and test-counts reads that as a run.
		args := []string{goTestCmd, flagJSON, "-count=1", "-shuffle=on", flagTimeout, r.limit.String(), r.pkg}
		if err := run(ctx, args, f, e.w); err != nil {
			o.f("red: %s: go test: %v\n", r.pkg, err)
			code = 1
		}
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		e.f("gate windows-tests: %v\n", err)
		return 1
	}
	got, err := ended(f)
	if err != nil {
		o.f("red: %s holds a line that is not go test's: %v\n", events, err)
		code = 1
	}
	have := 0
	for _, r := range rows {
		if got[r.pkg] == "" {
			o.f("red: %s has no result: it never ran, or was cut off\n", r.pkg)
			code = 1
			continue
		}
		have++
	}
	o.f("windows-tests: %d of %d packages have a result; events in %s\n", have, len(rows), events)
	return code
}

// windowsTestsArgs is the command's: -events <file> -packages <names> -limit <duration> <list>.
func windowsTestsArgs(ctx context.Context, r []string, run goAppend, o, e *lines) int {
	if len(r) != 7 || r[0] != "-events" || r[1] == "" || r[2] != "-packages" || r[4] != "-limit" {
		e.f("usage: gate windows-tests -events <file> -packages <names, or empty> -limit <duration> <list>\n")
		return 2
	}
	limit, err := time.ParseDuration(r[5])
	if err != nil || limit <= 0 {
		e.f("gate windows-tests: -limit %q is not a time\n", r[5])
		return 2
	}
	list, err := os.ReadFile(r[6]) //nolint:gosec // the list the task names
	if err != nil {
		e.f("gate windows-tests: %v\n", err)
		return 1
	}
	rows, err := winRows(string(list), r[3], limit)
	if err != nil {
		e.f("gate windows-tests: %s: %v\n", r[6], err)
		return 1
	}
	return windowsTests(ctx, rows, r[1], run, o, e)
}
