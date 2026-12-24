package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// gate/exemptions.yaml's rows, which gragas reads for arch.ports.24: a file that carries a system's
// own code has one, and a file that carries none now has none. The scan of the words finds that code
// too, so one reading of the tree holds both the lists and the rows, on every branch push.

// osExemptFile is the rows' file, below the clone's folder.
const osExemptFile = "gate/exemptions.yaml"

// osCode is the ids of the table whose hit is a system's own code, and not only a word of its: a file
// for one system by its name or its build line, a read of which system this is, one system's calls,
// and its process files and kernel values.
func osCode() []string {
	return []string{"file-system", "build-system", "code-runtime.GOOS", "code-runtime.GOARCH", "import-syscall", "import-sys",
		"import-gopsutil", "path-proc", "prog-sysctl", "code-sysctl"}
}

// exemptProblems is what is wrong between hits, the tree's, and rows, the paths the rows name: a
// file with a system's code and no row, and a row whose file has none.
func exemptProblems(hits map[string][]osHit, rows []string) []string {
	var out []string
	coded, code := map[string]bool{}, osCode()
	for _, f := range slices.Sorted(maps.Keys(hits)) {
		var at []string
		for _, h := range hits[f] {
			if slices.Contains(code, h.id) {
				at = append(at, fmt.Sprintf("line %d, %s %q", h.line, h.id, clipped(h.text)))
			}
		}
		coded[f] = len(at) > 0
		if coded[f] && !slices.Contains(rows, f) {
			out = append(out, fmt.Sprintf("%s carries a system's own code with no row in %s: move it to the platform library that covers the need, or ask the platform lane\n    %s",
				f, osExemptFile, strings.Join(at, "\n    ")))
		}
	}
	for _, r := range rows {
		if !coded[r] {
			out = append(out, fmt.Sprintf("%s has a row in %s and carries no system's code now: take the row off", r, osExemptFile))
		}
	}
	return out
}

// exemptRises is each of rows the merge base's, was, do not cover: only a file that moved takes a
// row along.
func exemptRises(rows, was []string, git osChanges) []string {
	var out []string
	for _, r := range rows {
		if !slices.Contains(was, r) && !slices.Contains(was, git.moved[r]) {
			out = append(out, fmt.Sprintf("%s adds %s, which it does not hold at the merge base: the rows only fall", osExemptFile, r))
		}
	}
	return out
}
