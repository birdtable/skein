package main

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
)

// freezeCheck holds a drain's heads to the head check's lines in the run
// logs (#3836, LC-1): before a cut the hub and e2e freeze only a head whose
// own line, at its exact commit, is green. heads is the list, or a file of
// it: PR and commit pairs, #3856=ee15a26b, #3856 ee15a26b or #3856 at
// ee15a26b, split by spaces, commas or lines. logs are the run logs the task
// read off the default branch, as skein proven does; the newest line for a
// head's commit is its verdict. It names every head with no line, with lines
// only for another commit, or whose line is red, and exits 1 if it names one;
// a list it cannot read is 2, and a run log it cannot read is 1, never a head
// passed for want of its line (R9). logs are read in the order given, oldest
// first, and - is the input, the task's run logs end to end.
func freezeCheck(heads string, logs []string, o, e *lines) int {
	want, err := readHeads(heads)
	if err != nil {
		e.f("gate freeze-check: %v\n", err)
		return 2
	}
	var seen []checkLine
	for _, p := range logs {
		b, err := readLog(p)
		if err != nil {
			e.f("gate freeze-check: the run log %s is unread: %v\n", p, err)
			return 1
		}
		seen = append(seen, checkLines(string(b))...)
	}
	named := 0
	for _, h := range want {
		if why := headVerdict(h, seen); why != "" {
			named++
			o.f("%s at %s: %s\n", h.pr, h.commit, why)
			continue
		}
		o.f("%s at %s: green\n", h.pr, h.commit)
	}
	if named > 0 {
		o.f("freeze-check: %d of %d heads hold no green head check at their commit: leave them out of the freeze\n", named, len(want))
		return 1
	}
	o.f("freeze-check: every one of %d heads has a green head check at its commit\n", len(want))
	return 0
}

// readLog is the run log at p, or the input for -.
func readLog(p string) ([]byte, error) {
	if p == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(p) //nolint:gosec // a run log the caller names
}

// A wanted head is a pull request and the commit the drain freezes it at.
type wanted struct{ pr, commit string }

// A checkLine is one HEAD-CHECK line: its pull request, its commit, and the
// tiers it names red, none on a green line.
type checkLine struct {
	pr, commit string
	reds       string
}

// lineShape is the line headCheck writes, wherever a run log puts it on a
// line: green names the tree, red the red tiers and no tree.
var lineShape = regexp.MustCompile(`HEAD-CHECK \([^)]*\): (#\d+) at ([0-9a-f]{7,40}) on main [0-9a-f]{7,40} — (?:tree [0-9a-f]{7,40}: |red: ([^;]*);)`)

// checkLines are text's HEAD-CHECK lines, in its order.
func checkLines(text string) []checkLine {
	var out []checkLine
	for _, m := range lineShape.FindAllStringSubmatch(text, -1) {
		out = append(out, checkLine{pr: m[1], commit: m[2], reds: m[3]})
	}
	return out
}

// headVerdict is why h may not be frozen, "" when its newest line at its commit is
// green.
func headVerdict(h wanted, seen []checkLine) string {
	var at *checkLine
	var others []string
	for i, l := range seen {
		switch {
		case l.pr != h.pr:
		case sameCommit(l.commit, h.commit):
			at = &seen[i]
		case !slices.Contains(others, short(l.commit)):
			others = append(others, short(l.commit))
		}
	}
	switch {
	case at != nil && at.reds != "":
		return "red: " + at.reds
	case at != nil:
		return ""
	case len(others) > 0:
		return "no head check at this commit; the run logs hold one only for " + strings.Join(others, ", ")
	}
	return "no head check line in the run logs"
}

// short is a commit's first eight digits, or all it has.
func short(c string) string { return c[:min(8, len(c))] }

// sameCommit is whether two hashes, either shortened, name one commit.
func sameCommit(a, b string) bool { return strings.HasPrefix(a, b) || strings.HasPrefix(b, a) }

// headPair is one entry of a head list.
var headPair = regexp.MustCompile(`^#?(\d+)(?:\s*[=@]\s*|\s+at\s+|\s+)([0-9a-f]{7,40})(?:\s+|$)`)

// readHeads is the head list arg holds, or the file it names holds.
func readHeads(arg string) ([]wanted, error) {
	text := arg
	if st, err := os.Stat(arg); err == nil && st.Mode().IsRegular() { //nolint:gosec // the head list the caller names
		b, err := os.ReadFile(arg) //nolint:gosec // the head list the caller names
		if err != nil {
			return nil, err
		}
		text = string(b)
	}
	var out []wanted
	for _, s := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == ',' }) {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		for rest := s; rest != ""; {
			m := headPair.FindStringSubmatch(rest)
			if m == nil {
				return nil, fmt.Errorf("%q is not a head: write the pull request and its commit, #3856=ee15a26b", rest)
			}
			out = append(out, wanted{pr: "#" + m[1], commit: m[2]})
			rest = rest[len(m[0]):]
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the head list %q names no head", arg)
	}
	return out, nil
}
