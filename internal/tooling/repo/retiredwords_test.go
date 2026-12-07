package repo

// The words skein no longer uses for its own parts, over every Go and
// Markdown file. Most have no use left and take none. A few are still right in
// places: "the watch" names the process up --watch runs, "runner" names other
// things, and a table of surfaces has a "desktop server" column. The list in
// testdata/retired-words.txt holds those uses, a count for each file, and only
// shrinks.

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A retired word, and how it is read. Held is a word the list may allow;
// every other takes no use at all.
type retiredWord struct {
	name   string
	match  *regexp.Regexp
	except *regexp.Regexp
	mdOnly bool
	held   bool
}

func retiredWords() []retiredWord {
	return []retiredWord{
		{name: "controller", match: regexp.MustCompile(`(?i)\bcontrollers?\b`)},
		{name: "runner mode", match: regexp.MustCompile(`(?i)\brunner mode\b`)},
		{name: "desktop server", match: regexp.MustCompile(`(?i)\bdesktop server\b`), held: true},
		{name: "overview apps", match: regexp.MustCompile(`(?i)\boverview apps?\b`)},
		{name: "one binary, three modes", match: regexp.MustCompile(`(?i)\bone binary, three modes\b`)},
		{name: "the watch", match: regexp.MustCompile(`(?i)\bthe watch\b`), held: true},
		// Lower case and in prose only, so a Go type named Runner passes; so do the
		// machines a CI job runs on.
		{name: "runner", match: regexp.MustCompile(`\brunners?\b`), except: regexp.MustCompile(`\b(CI|[Hh]osted|ubuntu|macOS) runners?\b`), mdOnly: true, held: true},
	}
}

const retiredList = "testdata/retired-words.txt"

// retiredCounts is each word's uses in one file, keyed "path<tab>word".
func retiredCounts(counts map[string]int, file string, src []byte) {
	md := path.Ext(file) == ".md"
	for _, w := range retiredWords() {
		if w.mdOnly && !md {
			continue
		}
		n := len(w.match.FindAll(src, -1))
		if w.except != nil {
			n -= len(w.except.FindAll(src, -1))
		}
		if n > 0 {
			counts[file+"\t"+w.name] = n
		}
	}
}

// retiredFaults is where the tree and the list differ.
func retiredFaults(counts map[string]int, list string) []string {
	held := map[string]bool{}
	for _, w := range retiredWords() {
		held[w.name] = w.held
	}
	var out []string
	allowed := map[string]int{}
	for line := range strings.Lines(list) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 || !held[f[1]] {
			out = append(out, fmt.Sprintf("%s: %q is not a file, a word the list may hold and a count, with tabs between", retiredList, line))
			continue
		}
		n, err := strconv.Atoi(f[2])
		if err != nil || n < 1 {
			out = append(out, fmt.Sprintf("%s: %q has no count", retiredList, line))
			continue
		}
		allowed[f[0]+"\t"+f[1]] = n
	}
	for k, n := range counts {
		file, word, _ := strings.Cut(k, "\t")
		switch had := allowed[k]; {
		case n > had:
			out = append(out, fmt.Sprintf("%s says %q %d times and may %d: use the name skein has for it now", file, word, n, had))
		case n < had:
			out = append(out, fmt.Sprintf("%s says %q %d times now: lower its line in %s from %d", file, word, n, retiredList, had))
		}
	}
	for k := range allowed {
		if counts[k] == 0 {
			file, word, _ := strings.Cut(k, "\t")
			out = append(out, fmt.Sprintf("%s says %q no more: delete its line in %s", file, word, retiredList))
		}
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: a retired word is written again, and a
// reader takes it for a part of skein that is not there.
func TestNoNewUseOfARetiredWord(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	counts := map[string]int{}
	for file, f := range tree {
		if ext := path.Ext(file); ext != ".go" && ext != ".md" {
			continue
		}
		// Released notes are history, testdata is input, and this file names the words.
		if file == "CHANGELOG.md" || strings.HasPrefix(file, ".changes/") || strings.Contains(file, "testdata/") ||
			file == "internal/tooling/repo/retiredwords_test.go" {
			continue
		}
		retiredCounts(counts, file, f.Data)
	}
	if len(counts) == 0 {
		t.Fatal("no use found of any word, so this read nothing")
	}
	for _, f := range retiredFaults(counts, string(tree["internal/tooling/repo/"+retiredList].Data)) {
		t.Error(f)
	}
}

// What it costs when this fails: the check above passes a new use.
func TestRetiredWordsAreCaught(t *testing.T) {
	t.Parallel()
	counts := map[string]int{}
	retiredCounts(counts, "a.md", []byte("The Controller. A hosted runner and a Runner. A runner. The watch."))
	retiredCounts(counts, "a.go", []byte("// a runner for the controller"))
	want := map[string]int{"a.md\tcontroller": 1, "a.md\trunner": 1, "a.md\tthe watch": 1, "a.go\tcontroller": 1}
	if fmt.Sprint(counts) != fmt.Sprint(want) {
		t.Fatalf("counts = %v, want %v", counts, want)
	}
	got := retiredFaults(counts, "a.md\tthe watch\t1\na.md\trunner\t2\nb.md\trunner\t1\na.go\tcontroller\t1\n")
	if len(got) != 5 { // two controllers, the list's line for one, a count to lower, a line to delete
		t.Fatalf("faults = %d, want 5:\n%s", len(got), strings.Join(got, "\n"))
	}
}
