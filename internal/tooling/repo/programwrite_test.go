package repo

import (
	"regexp"
	"strings"
	"testing"
)

// execWrite is a write of a file whose mode lets its owner run it: a program
// a test writes and then runs.
var execWrite = regexp.MustCompile(`os\.(WriteFile|OpenFile)\(.*[^0-9a-z]0o?[1357][0-7][0-7]\)`)

// programWritesToMove are the files that still write a program by os.WriteFile,
// with how many; each moves to isolate.WriteProgram and leaves this list, which
// only shrinks (#3609).
func programWritesToMove() map[string]int {
	return map[string]int{
		"acceptance/gitconfigenv_test.go":  1,
		"acceptance/install_smoke_test.go": 1,
		"repo/release_test.go":             3,
	}
}

// #3609: a test that writes a program and runs it while a parallel test
// forks fails on Linux with "text file busy", since the forked child holds
// the write descriptor until its own exec (golang/go#22315). isolate.WriteProgram
// holds syscall.ForkLock over the write, so the tests write every program
// through it, and this refuses one written another way.
//
// What it costs when this fails: a test fails about once in 8 under -race on
// Linux, by which goroutine forked when, and a drain goes red on nothing.
func TestTestsWriteProgramsThroughTheForkLock(t *testing.T) {
	t.Parallel()
	found := map[string]int{}
	for path, f := range repoTree(t) {
		rel, ok := strings.CutPrefix(path, "internal/tooling/")
		if !ok || !strings.HasSuffix(rel, ".go") || rel == "isolate/program.go" || rel == "repo/programwrite_test.go" {
			continue
		}
		for i, line := range strings.Split(string(f.Data), "\n") {
			if execWrite.MatchString(line) {
				found[rel]++
				if programWritesToMove()[rel] == 0 {
					t.Errorf("internal/tooling/%s:%d writes a program by os: write it with isolate.WriteProgram: %s",
						rel, i+1, strings.TrimSpace(line))
				}
			}
		}
	}
	for f, n := range programWritesToMove() {
		switch {
		case found[f] > n:
			t.Errorf("internal/tooling/%s writes %d programs by os, more than the %d listed: write the new one with isolate.WriteProgram", f, found[f], n)
		case found[f] < n:
			t.Errorf("internal/tooling/%s writes %d programs by os, fewer than the %d listed: lower its count in programWritesToMove()", f, found[f], n)
		}
	}
}
