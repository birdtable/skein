package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// #3840 (LC-4): a red is run again once, alone, only when a row of gate/flakes.yaml matches
// both its name and its failure text. The planted controls: the listed test failing with other
// text stays red, a test with no row stays red, and a listed flake red again on its retry stays
// red. None of the controls runs anything.
//
// What it costs when this fails: a real red is retried until it passes and lands, or a known
// flake holds a proof for a ruling again.
func TestAKnownFlakeIsRetriedOnceAloneAndAnyOtherRedStaysRed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	list := write(t, dir, "flakes.yaml", "format: 1\nflakes:\n"+
		`  - {test: TestTheCopy, package: internal/index, text: "SQLITE_BUSY|database is locked", ticket: "#818", added: 2026-12-04}`+"\n")
	for _, c := range []struct {
		name, pkg, test, output, again string
		code                           int
		say                            string
		runs                           []string
	}{
		{"listed, its own text, green again", "github.com/birdtable/skein/internal/index", "TestTheCopy", "versions_test.go:80: SQLITE_BUSY", "", 0,
			"retried: gate/flakes.yaml:3 internal/index TestTheCopy (#818)", []string{"internal/index TestTheCopy"}},
		{"listed by its folder", "./internal/index", "TestTheCopy", "database is locked", "", 0, "retried: ", []string{"internal/index TestTheCopy"}},
		{"control: listed, other text", "internal/index", "TestTheCopy", "got 3 rows, want 2", "", 1, "matches no row", nil},
		{"control: no row", "internal/index", "TestAnother", "SQLITE_BUSY", "", 1, "matches no row", nil},
		{"control: listed name, other package", "internal/view", "TestTheCopy", "SQLITE_BUSY", "", 1, "matches no row", nil},
		{"control: red again on its retry", "internal/index", "TestTheCopy", "SQLITE_BUSY", "FAIL again", 1,
			"red: TestTheCopy failed its one retry under gate/flakes.yaml:3", []string{"internal/index TestTheCopy"}},
	} {
		out := write(t, dir, "out", c.output)
		var runs []string
		rerun := func(pkg, test string) (string, error) {
			runs = append(runs, pkg+" "+test)
			if c.again != "" {
				return c.again, errors.New("exit status 1")
			}
			return "ok", nil
		}
		var so, se bytes.Buffer
		code := retry(list, red{pkg: c.pkg, test: c.test, output: out}, rerun, &lines{w: &so}, &lines{w: &se})
		if code != c.code || !strings.Contains(so.String(), c.say) || strings.Join(runs, ";") != strings.Join(c.runs, ";") {
			t.Errorf("%s: exit %d, said %q (stderr %q), ran %q; want exit %d saying %q, running %q", c.name, code, so.String(), se.String(), runs, c.code, c.say, c.runs)
		}
	}
}

// The -run pattern of a retry runs the one test, and a subtest by each level of its name.
func TestARetryRunsTheTestAlone(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"TestTheCopy":        "^TestTheCopy$",
		"TestA/one_case":     "^TestA$/^one_case$",
		"TestB/with.a+regex": `^TestB$/^with\.a\+regex$`,
	} {
		if got := runOnly(in); got != want {
			t.Errorf("runOnly(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every row of the tracked list is whole and names a test its package has, and a row that is
// not whole is refused with its line.
func TestTheFlakesFileHoldsOnlyWholeRows(t *testing.T) {
	t.Parallel()
	fs, err := readFlakes(filepath.Join(root(t), flakesFile))
	if err != nil || len(fs) == 0 {
		t.Fatalf("%s: %d rows, %v", flakesFile, len(fs), err)
	}
	for _, f := range fs {
		src, err := filepath.Glob(filepath.Join(root(t), filepath.FromSlash(f.pkg), "*_test.go"))
		found := false
		for _, p := range src {
			found = found || strings.Contains(read(t, p[len(root(t))+1:]), "func "+f.test+"(")
		}
		if err != nil || !found {
			t.Errorf("%s: no func %s in %s's tests", f, f.test, f.pkg)
		}
	}
	dir := t.TempDir()
	for row, want := range map[string]string{
		`{test: T, package: p, text: "x", ticket: B-1}`:                     "line 3: no added",
		`{test: T, package: p, text: "(", ticket: B-1, added: 2026-12-04}`:  "line 3: text",
		`{test: T, package: p, text: "x", ticket: soon, added: 2026-12-04}`: "names no issue",
		`{test: T, package: p, text: "x", ticket: "#3840", added: 4 Dec}`:   "is not a day",
		`{package: p, text: "x", ticket: "#3840", added: 2026-12-04}`:       "line 3: no test",
	} {
		p := write(t, dir, "f.yaml", "format: 1\nflakes:\n  - "+row+"\n")
		if _, err := readFlakes(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", row, err, want)
		}
	}
}
