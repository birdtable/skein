package repo

import (
	"strings"
	"testing"
)

// untimedStarts are the files that count a program start and print no trace
// line of it, each with why: go-gitrun tells a run's start only after it
// returns, with no time.
func untimedStarts() map[string]string {
	return map[string]string{
		"internal/adapters/git/run.go": "git's writes: gitrun's WithOnRun hands no time, and no command line's read runs one",
	}
}

// Every file that counts a program skein starts (runcost.Started) prints a
// trace line of it too (runcost.Trace), its program, its verb and its time,
// so SKEIN_STATUS_TRACE=1 says where a command's time went. A file that
// can't is named in untimedStarts, with why, and a row there whose file no
// longer counts a start is stale.
//
// What it costs when this fails: a command's trace times only part of its
// work, as a send on a fleet of 35 repos traced 10 ms of its 3.7 s, and the
// rest has to be found by guessing.
func TestEveryProgramStartIsTraced(t *testing.T) {
	t.Parallel()
	starts := 0
	counted := map[string]bool{}
	for rel, f := range repoTree(t) {
		if !strings.HasPrefix(rel, "internal/") || !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			continue
		}
		src := string(f.Data)
		if !strings.Contains(src, "runcost.Started(") {
			continue
		}
		starts++
		counted[rel] = true
		if _, excused := untimedStarts()[rel]; !excused && !strings.Contains(src, "runcost.Trace(") {
			t.Errorf("%s counts a program start (runcost.Started) and prints no trace line of it: add defer runcost.Trace(\"<program> <verb>\")() beside it", rel)
		}
	}
	if starts < 5 {
		t.Fatalf("found %d files that start a program: the tree read nothing", starts)
	}
	for f := range untimedStarts() {
		if !counted[f] {
			t.Errorf("untimedStarts names %s, which counts no program start: drop its row", f)
		}
	}
}
