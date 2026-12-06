package repo

// skein takes every lock through go-files' lock, so no Go file calls
// flock by hand. It was a ratchet, testdata/flock-baseline, until the last
// sites, the heavy-job slots' ticket queue, moved to go-files' lock
// (#3546): now no site is left, and none may come back.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// flockCall is a hand-made flock: the call through x/sys/unix or syscall,
// or its exclusive flag.
var flockCall = regexp.MustCompile(`\b(unix|syscall)\.Flock\b|\bLOCK_EX\b`)

// flockCounts is how many hand-made flocks each Go file of files holds,
// for those that hold any. This file, which names them, is left out.
func flockCounts(files map[string][]byte) map[string]int {
	out := map[string]int{}
	for p, src := range files {
		if !strings.HasSuffix(p, ".go") || p == "internal/tooling/repo/flock_test.go" {
			continue
		}
		if n := len(flockCall.FindAllIndex(src, -1)); n > 0 {
			out[p] = n
		}
	}
	return out
}

// flockFaults is each file that calls flock by hand.
func flockFaults(counts map[string]int) []string {
	var out []string
	for p, n := range counts {
		out = append(out, fmt.Sprintf("%s calls flock by hand %d times: take the lock through go-files' lock", p, n))
	}
	slices.Sort(out)
	return out
}

// No Go file calls unix.Flock or syscall.Flock, or names LOCK_EX. A site
// planted in a file is found.
//
// What it costs when this fails: a lock made by hand again, with no note of
// its holder, and the Windows build, which has no flock, broken by it.
func TestNoFlockByHandPastTheBaseline(t *testing.T) {
	t.Parallel()
	files := map[string][]byte{}
	for p, f := range repoTree(t) {
		files[p] = f.Data
	}
	for _, f := range flockFaults(flockCounts(files)) {
		t.Error(f)
	}

	plant := "\tif err := unix.Flock(fd, unix.LOCK_EX); err != nil {\n"
	for _, p := range []string{"internal/kernel/paths/paths.go", "internal/plan/watchlock.go"} {
		planted := map[string][]byte{}
		for q, src := range files {
			planted[q] = src
		}
		planted[p] = append(append([]byte{}, files[p]...), plant...)
		if got := flockFaults(flockCounts(planted)); !slices.ContainsFunc(got, func(f string) bool { return strings.HasPrefix(f, p+" ") }) {
			t.Errorf("a flock planted in %s was not found: %q", p, got)
		}
	}
}
