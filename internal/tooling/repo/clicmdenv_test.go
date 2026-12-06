package repo

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The cli/cmd tests that set the process environment (#825, G-635): a t.Setenv keeps its test
// off t.Parallel, and most of them set only a folder that a command could be handed. Every call
// left is a line of testdata/setenv-exceptions/cli-cmd.txt with its reason, keyed by file, test
// and variable, not by line, so an edit elsewhere in a file moves none of them. The list only
// shrinks: a call it does not hold is red, and so is a line no call makes.
const cliCmdEnvList = "testdata/setenv-exceptions/cli-cmd.txt"

var (
	setenvCall = regexp.MustCompile(`\bt\.Setenv\(\s*([^,]+?)\s*,`)
	funcLine   = regexp.MustCompile(`^func (?:\([^)]*\) )?(\w+)`)
)

// cliCmdSetenvs are the t.Setenv calls in internal/cli/cmd's tests, counted as text: each key,
// "<file> <test> <variable>", with the file:line of every call that makes it.
func cliCmdSetenvs(t *testing.T, dir string) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string][]string{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		fn := "-"
		for i, line := range strings.Split(string(data), "\n") {
			if m := funcLine.FindStringSubmatch(line); m != nil {
				fn = m[1]
			}
			for _, m := range setenvCall.FindAllStringSubmatch(line, -1) {
				key := fmt.Sprintf("%s %s %s", filepath.Base(f), fn, strings.Trim(m[1], `"`))
				calls[key] = append(calls[key], fmt.Sprintf("%s:%d", filepath.Base(f), i+1))
			}
		}
	}
	return calls
}

// cliCmdExceptions are the list's lines, "<file> <test> <variable>: <reason>", each key with the
// line numbers that name it; a line with no reason is red.
func cliCmdExceptions(t *testing.T, path string) map[string][]int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	list := map[string][]int{}
	s := bufio.NewScanner(f)
	for n := 1; s.Scan(); n++ {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, reason, ok := strings.Cut(line, ": ")
		if !ok || strings.TrimSpace(reason) == "" || len(strings.Fields(key)) != 3 {
			t.Errorf("%s:%d is not \"<file> <test> <variable>: <reason>\": %q", path, n, line)
			continue
		}
		list[key] = append(list[key], n)
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return list
}

// setenvFaults is every call the list does not hold, and every line no call makes.
func setenvFaults(calls map[string][]string, list map[string][]int) []string {
	var out []string
	for key, at := range calls {
		if extra := len(at) - len(list[key]); extra > 0 {
			out = append(out, fmt.Sprintf("%s sets %s with no line of %s for it (%d past the list's %d): hand the test its folders (ownDirs), or list it with its reason", strings.Join(at, ", "), strings.Fields(key)[2], cliCmdEnvList, extra, len(list[key])))
		}
	}
	for key, ns := range list {
		if stale := len(ns) - len(calls[key]); stale > 0 {
			out = append(out, fmt.Sprintf("%s:%v names %q, which %d fewer calls make: delete the line, the list only shrinks", cliCmdEnvList, ns[len(ns)-stale:], key, stale))
		}
	}
	slices.Sort(out)
	return out
}

func TestCliCmdSetsNoEnvOutsideItsExceptions(t *testing.T) {
	t.Parallel()
	calls := cliCmdSetenvs(t, filepath.Join(root(t), "internal", "cli", "cmd"))
	list := cliCmdExceptions(t, filepath.Join(root(t), "internal", "tooling", "repo", cliCmdEnvList))
	for _, f := range setenvFaults(calls, list) {
		t.Error(f)
	}
	n := 0
	for _, at := range calls {
		n += len(at)
	}
	t.Logf("%d t.Setenv calls in internal/cli/cmd's tests", n)

	// the control: a call the list does not hold is red, naming it, and so is a line none makes
	planted := map[string][]string{"x_test.go TestX XDG_STATE_HOME": {"x_test.go:9"}}
	if f := setenvFaults(planted, nil); len(f) != 1 || !strings.Contains(f[0], "x_test.go:9") {
		t.Errorf("an unlisted t.Setenv was not named: %q", f)
	}
	if f := setenvFaults(nil, map[string][]int{"x_test.go TestX HOME": {4}}); len(f) != 1 || !strings.Contains(f[0], "[4]") {
		t.Errorf("a line no call makes was not named: %q", f)
	}
}
