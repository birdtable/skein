package main

import (
	"go/scanner"
	"go/token"
	"strconv"
	"strings"
)

// A hunk is one @@ of git diff -U0 on a test file: where its added lines start and how many there
// are, and the lines it took out and put in.
type hunk struct {
	file         string
	start, count int
	minus, plus  []string
}

// renameMin is how many hunks must make the same rename before it is taken for one: a callee
// renamed shows in each test that calls it, and a single swap of one name for another is a change.
const renameMin = 2

// renameOnly says, for each hunk, whether it only renamed identifiers: it took out and put in the
// same number of lines, each pair of lines scans to the same tokens but for identifiers, and every
// identifier it changed is one rename (an old name to a new, and no other way round) that at
// least renameMin hunks of the diff make. A hunk that adds or removes a line, or changes a
// literal, an operator or an argument, is not one.
func renameOnly(hunks []hunk) []bool {
	pairs := make([]map[[2]string]bool, len(hunks))
	for i, h := range hunks {
		pairs[i] = renamesIn(h)
	}
	seen := map[[2]string]int{}
	to, from := map[string]string{}, map[string]string{}
	bad := map[string]bool{}
	for _, ps := range pairs {
		for p := range ps {
			seen[p]++
			if n, ok := to[p[0]]; ok && n != p[1] {
				bad[p[0]], bad[n] = true, true
			}
			if o, ok := from[p[1]]; ok && o != p[0] {
				bad[p[1]], bad[o] = true, true
			}
			to[p[0]], from[p[1]] = p[1], p[0]
		}
	}
	out := make([]bool, len(hunks))
	for i, ps := range pairs {
		out[i] = len(ps) > 0
		for p := range ps {
			if seen[p] < renameMin || bad[p[0]] || bad[p[1]] {
				out[i] = false
			}
		}
	}
	return out
}

// renamesIn is the (old, new) identifier pairs one hunk changes, none when it changes anything else.
func renamesIn(h hunk) map[[2]string]bool {
	if h.count == 0 || len(h.minus) == 0 || len(h.minus) != len(h.plus) || h.count != len(h.plus) {
		return nil
	}
	out := map[[2]string]bool{}
	for i := range h.minus {
		a, b := tokensOf(h.minus[i]), tokensOf(h.plus[i])
		if a == nil || len(a) != len(b) {
			return nil
		}
		for j := range a {
			if a[j] == b[j] {
				continue
			}
			if a[j].tok != token.IDENT || b[j].tok != token.IDENT {
				return nil
			}
			out[[2]string{a[j].lit, b[j].lit}] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type tok struct {
	tok token.Token
	lit string
}

// tokensOf is a line's Go tokens, comments left out, with an identifier's and a literal's text, and
// nil where the line does not scan.
func tokensOf(line string) []tok {
	var s scanner.Scanner
	var bad bool
	fset := token.NewFileSet()
	src := []byte(line)
	s.Init(fset.AddFile("", fset.Base(), len(src)), src, func(token.Position, string) { bad = true }, 0)
	out := []tok{}
	for {
		_, t, lit := s.Scan()
		if t == token.EOF {
			break
		}
		if t == token.SEMICOLON && lit == "\n" {
			continue
		}
		if t != token.IDENT && !t.IsLiteral() {
			lit = t.String()
		}
		out = append(out, tok{t, lit})
	}
	if bad || strings.TrimSpace(line) == "" {
		return nil
	}
	return out
}

// readHunks is the hunks of git diff -U0's output on test files, with the lines each took out and put in.
func readHunks(diff string) []hunk {
	var hunks []hunk
	file := ""
	for line := range strings.Lines(diff) {
		line = strings.TrimRight(line, "\n")
		if name, ok := strings.CutPrefix(line, "+++ "); ok {
			file = testFileOf(name)
			continue
		}
		if file == "" {
			continue
		}
		if m := hunkHead.FindStringSubmatch(line); m != nil {
			start, count := hunkSpan(m)
			hunks = append(hunks, hunk{file: file, start: start, count: count})
		} else if len(hunks) > 0 {
			hunks[len(hunks)-1].take(line)
		}
	}
	return hunks
}

// testFileOf is the test file a "+++ " line names, none for any other.
func testFileOf(name string) string {
	if name, ok := strings.CutPrefix(name, "b/"); ok && strings.HasSuffix(name, "_test.go") {
		return name
	}
	return ""
}

// hunkSpan is where a hunk head's added lines start and how many there are.
func hunkSpan(m []string) (start, count int) {
	start, _ = strconv.Atoi(m[1]) //nolint:errcheck // the pattern holds digits alone
	count = 1
	if m[2] != "" {
		count, _ = strconv.Atoi(m[2]) //nolint:errcheck // the pattern holds digits alone
	}
	return start, count
}

// take files one body line of the hunk under the lines it took out or put in.
func (h *hunk) take(line string) {
	switch {
	case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "--- "):
		h.minus = append(h.minus, line[1:])
	case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ "):
		h.plus = append(h.plus, line[1:])
	}
}
