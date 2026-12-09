package repo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// doorNumbersFile is the door's numbers, one line each: a number and the
// digest of the pinned messages it was given for (internal/kernel/spec).
const doorNumbersFile = "internal/kernel/spec/door_numbers.txt"

// The door's numbers only grow: every line of door_numbers.txt at the merge
// base of HEAD with origin/main is still there, the same and in its place, and
// a branch only adds lines after them. The spec package's own test holds the
// last line to the pinned messages and DoorVersion to its number, so a changed
// message needs a new line and a raised number. With no merge base (a tarball,
// a shallow clone, no origin/main), or a base without the file, it says so and
// holds nothing.
//
// What it costs when this fails: a branch changes a message of the door and
// rewrites the last line's digest with its number unmoved, so an engine and a
// skein of the same number read each other's messages wrong instead of
// refusing them.
func TestTheDoorNumbersOnlyGrow(t *testing.T) {
	t.Parallel()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..", "..")
	git := func(args ...string) (string, int) {
		out, code := isolate.Exec(t, root, testkit.Clean(os.Environ()), "", "git", args...)
		return strings.TrimSpace(out), code
	}
	base, code := git("merge-base", "HEAD", "refs/remotes/origin/main")
	if code != 0 {
		t.Logf("no merge base with origin/main, so the door's numbers have no lines to be held to: %s", base)
		return
	}
	old, code := git("show", base+":"+doorNumbersFile)
	if code != 0 {
		t.Logf("%s is not at the merge base %s, so it holds nothing", doorNumbersFile, base)
		return
	}
	f, ok := tree[doorNumbersFile]
	if !ok {
		t.Fatalf("%s is gone, and the merge base %s holds it: the door's numbers only grow", doorNumbersFile, base)
	}
	for _, p := range doorNumbersGrown(numberFileLines(old), numberFileLines(string(f.Data))) {
		t.Errorf("%s %s, as the merge base %s has it: the lines only grow. A changed message of the door takes a new line "+
			"(SKEIN_GOLDEN=write go test ./internal/kernel/spec adds it) and DoorVersion raised to its number", doorNumbersFile, p, base)
	}
}

// numberFileLines is the file's lines, without the end's empty one.
func numberFileLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// doorNumbersGrown is what keeps now from being had with lines added after
// it, one finding a line of had that is not now's line in its place.
func doorNumbersGrown(had, now []string) []string {
	var out []string
	for i, l := range had {
		switch {
		case i >= len(now):
			out = append(out, fmt.Sprintf("has lost line %d, %q", i+1, l))
		case now[i] != l:
			out = append(out, fmt.Sprintf("line %d is %q and was %q", i+1, now[i], l))
		}
	}
	return out
}

// The rule over two copies of the file: lines added after the old ones pass,
// and a rewritten digest, a renumbered line, a line taken out or one put
// before the old ones is red.
//
// What it costs when this fails: TestTheDoorNumbersOnlyGrow passes a
// rewritten line, and the door's number stays while its messages move.
func TestTheDoorNumbersRuleRefusesARewrite(t *testing.T) {
	t.Parallel()
	const one, two = "1 sha256:aa", "2 sha256:bb"
	for _, c := range []struct {
		name     string
		had, now []string
		red      bool
	}{
		{"the same", []string{one}, []string{one}, false},
		{"a line added", []string{one}, []string{one, two}, false},
		{"a first line, from none", nil, []string{one}, false},
		{"the digest rewritten", []string{one}, []string{"1 sha256:cc"}, true},
		{"the number rewritten", []string{one}, []string{"2 sha256:aa"}, true},
		{"a line taken out", []string{one, two}, []string{one}, true},
		{"a line put before", []string{one}, []string{"0 sha256:00", one}, true},
	} {
		if got := doorNumbersGrown(c.had, c.now); (len(got) > 0) != c.red {
			t.Errorf("%s: findings %q, want red %v", c.name, got, c.red)
		}
	}
}
