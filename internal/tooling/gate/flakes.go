package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// flakesFile is the tracked list of known flakes (#3840).
const flakesFile = "gate/flakes.yaml"

// module is the import path a package's folder is below.
const module = "github.com/birdtable/skein/"

// A flake is one row of gate/flakes.yaml: a test, its package's folder, the failure text it
// shows, and what tracks it.
type flake struct {
	line                     int
	test, pkg, ticket, added string
	text                     *regexp.Regexp
}

func (f flake) String() string {
	return fmt.Sprintf("%s:%d %s %s (%s)", flakesFile, f.line, f.pkg, f.test, f.ticket)
}

// readFlakes is every row of the flakes file at path, each one whole: a row missing a field,
// with a text that is not a regexp, a ticket that names none or a day that is not one is refused
// with its line, so the list never holds a row that matches by accident.
func readFlakes(path string) ([]flake, error) {
	rows, err := gatefile.Read(path, "flakes")
	if err != nil {
		return nil, err
	}
	fs := make([]flake, 0, len(rows))
	for _, r := range rows {
		f := flake{line: r.Line, test: r.Str("test"), pkg: r.Str("package"), ticket: r.Str("ticket"), added: r.Str("added")}
		for _, k := range []string{"test", "package", "text", "ticket", "added"} {
			if r.Str(k) == "" {
				return nil, fmt.Errorf("line %d: no %s", r.Line, k)
			}
		}
		if f.text, err = regexp.Compile(r.Str("text")); err != nil {
			return nil, fmt.Errorf("line %d: text: %w", r.Line, err)
		}
		if !ticketID().MatchString(f.ticket) {
			return nil, fmt.Errorf("line %d: ticket %q names no issue (#N) or register row", r.Line, f.ticket)
		}
		if _, err := time.Parse(time.DateOnly, f.added); err != nil {
			return nil, fmt.Errorf("line %d: added %q is not a day, YYYY-MM-DD", r.Line, f.added)
		}
		fs = append(fs, f)
	}
	return fs, nil
}

// folder is a package as the flakes file names it: its folder below the module.
func folder(pkg string) string {
	return strings.TrimPrefix(strings.TrimPrefix(pkg, module), "./")
}

// matchFlake is the row a red matches by its package, its name and its failure text, both at
// once: a known test that fails some other way is a real red, and so is a test with no row.
func matchFlake(fs []flake, pkg, test, output string) (flake, bool) {
	for _, f := range fs {
		if f.pkg == folder(pkg) && f.test == test && f.text.MatchString(output) {
			return f, true
		}
	}
	return flake{}, false
}

// runOnly is the -run pattern that runs test alone: each level of a subtest's name anchored.
func runOnly(test string) string {
	parts := strings.Split(test, "/")
	for i, p := range parts {
		parts[i] = "^" + regexp.QuoteMeta(p) + "$"
	}
	return strings.Join(parts, "/")
}

// rerunAlone runs one test of one package, its folder below the module, once, by itself, from the clone, and is its error.
func rerunAlone(ctx context.Context, pkg, test string) (string, error) {
	c := exec.CommandContext(ctx, "go", "test", "-count=1", "-run", runOnly(test), "./"+pkg) //nolint:gosec,forbidigo // the Go tool, as clitest starts it (gate/runs.txt), with a package and a test the flakes file names
	out, err := c.CombinedOutput()
	return string(out), err
}

// A red is a test a proof saw fail: its package, its name, and the file its failure text is in.
type red struct{ pkg, test, output string }

// retry is the one retry a known flake gets (#3840): the red test of pkg, whose failure text is
// in the file at r.output, is run again once, alone, when a row of the flakes file matches its
// name and its text. It says "retried: <row>" and exits 0 when that run is green; otherwise it
// says "red: " and why, and exits 1.
func retry(flakes string, r red, rerun func(pkg, test string) (string, error), o, e *lines) int {
	pkg, test := r.pkg, r.test
	fs, err := readFlakes(flakes)
	if err != nil {
		e.f("gate retry: %s: %v\n", flakes, err)
		return 2
	}
	text, err := os.ReadFile(r.output)
	if err != nil {
		e.f("gate retry: the failure text: %v\n", err)
		return 2
	}
	f, ok := matchFlake(fs, pkg, test, string(text))
	if !ok {
		o.f("red: %s %s matches no row of %s by its name and its failure text\n", folder(pkg), test, flakes)
		return 1
	}
	if out, err := rerun(folder(pkg), test); err != nil {
		o.f("red: %s failed its one retry under %s\n%s", test, f, out)
		return 1
	}
	o.f("retried: %s\n", f)
	return 0
}
