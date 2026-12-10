package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// The kinds of row gate/repotests.txt holds.
const (
	rowRuns = "runs"
	rowSlow = "slow"
)

// The repo's own checks a branch push runs (B-721), by gate/repotests.txt. A "runs" row names a
// package of checks and the paths that make it run at all; a "slow" row names tests of such a
// package that take a second or more and every path they read, and they are skipped while
// none of those paths changed. Every other test of a package that runs, runs: a test no row
// names may read any path, so it is never skipped (R9: any doubt runs the check).

// repoRow is one row of the table: its kind ("runs" or "slow"), the package, the tests a slow
// row names as a -run pattern ("" for a runs row) and the paths it names.
type repoRow struct {
	kind, pkg, tests string
	paths            []string
}

// repoRows reads the table: tab-separated rows, "runs <package> <paths>" or
// "slow <package> <tests> <paths>", the paths space-separated; # comments and blank lines left
// out. A path is "*" for every path, a folder ending in "/", a file's extension as "*.go", or
// one file.
func repoRows(text string) ([]repoRow, error) {
	var rows []repoRow
	for i, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Split(l, "\t")
		bad := fmt.Errorf("line %d is not a runs or a slow row: %q", i+1, l)
		switch {
		case len(f) == 3 && f[0] == rowRuns && strings.HasPrefix(f[1], "./"):
			rows = append(rows, repoRow{kind: f[0], pkg: f[1], paths: strings.Fields(f[2])})
		case len(f) == 4 && f[0] == rowSlow && strings.HasPrefix(f[1], "./") && f[2] != "":
			rows = append(rows, repoRow{kind: f[0], pkg: f[1], tests: f[2], paths: strings.Fields(f[3])})
		default:
			return nil, bad
		}
		if len(rows[len(rows)-1].paths) == 0 {
			return nil, bad
		}
	}
	return rows, nil
}

// names says whether the row names path.
func (r repoRow) names(path string) bool {
	for _, p := range r.paths {
		switch {
		case p == "*":
			return true
		case strings.HasSuffix(p, "/") && strings.HasPrefix(path, p),
			strings.HasPrefix(p, "*.") && strings.HasSuffix(path, p[1:]),
			p == path:
			return true
		}
	}
	return false
}

// repoRuns is each package of checks a push of paths runs, in the table's order, with the
// -skip pattern of its slow tests none of whose paths changed ("" for none skipped). A push of
// no path runs nothing.
func repoRuns(rows []repoRow, paths []string) [][2]string {
	touched := func(r repoRow) bool { return slices.ContainsFunc(paths, r.names) }
	var out [][2]string
	for _, r := range rows {
		if r.kind != rowRuns || !touched(r) {
			continue
		}
		var skip []string
		for _, s := range rows {
			if s.kind == rowSlow && s.pkg == r.pkg && !touched(s) {
				skip = append(skip, s.tests)
			}
		}
		out = append(out, [2]string{r.pkg, strings.Join(skip, "|")})
	}
	return out
}

// repotests prints the packages of checks the changed paths run, one line each: the package, a
// tab and the -skip pattern of its slow tests the push does not reach. A table that cannot be
// read is red, so a broken table never runs less than it says.
func repotests(file string, paths []string, o, e *lines) int {
	text, err := os.ReadFile(file) //nolint:gosec // the table the Taskfile names
	if err != nil {
		e.f("gate repotests: %v\n", err)
		return 1
	}
	rows, err := repoRows(string(text))
	if err != nil {
		e.f("gate repotests: %s: %v\n", file, err)
		return 1
	}
	for _, r := range repoRuns(rows, paths) {
		o.f("%s\t%s\n", r[0], r[1])
	}
	return 0
}
