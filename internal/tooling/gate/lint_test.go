package main

import (
	"regexp"
	"strings"
	"testing"
)

// task lint runs golangci-lint with a cache and a lock of this clone's own:
// by default golangci-lint locks a file in the system's temp folder, and a
// second checkout's run beside it exits "parallel golangci-lint is running",
// so the gate failed at random while two checkouts ran it (B-334). Since A-27
// it also runs with --allow-parallel-runners, so its two GOOS runs never wait
// on each other's lock. (Ported from tooling/repo, where it held scripts/lint,
// #3450 B2.)
//
// What it costs when this fails: a red gate that says nothing about the
// change, and a push that waits for another clone's lint.
func TestEachCloneLintsWithItsOwnLock(t *testing.T) {
	t.Parallel()
	taskfile := read(t, "Taskfile.yml")
	// The results folder TMPDIR is set to is the clone's own.
	if !regexp.MustCompile(`(?m)^  OUT: '\{\{\.ROOT\}\}/\.tools/`).MatchString(taskfile) {
		t.Errorf("the Taskfile's OUT is not a folder of the clone's own")
	}
	block := taskBlock(taskfile, "lint")
	if block == "" {
		t.Fatal("the Taskfile has no lint task")
	}
	// each run, with the assignments before it: the shell's statement it is in, split at ;
	var runs [][]string
	for stmt := range strings.SplitSeq(block, ";") {
		if before, after, ok := strings.Cut(stmt, "{{.GOLANGCI}} run"); ok {
			runs = append(runs, []string{strings.TrimSpace(stmt), before, after})
		}
	}
	if len(runs) < 2 {
		t.Fatalf("task lint runs golangci-lint %d times, want one for each of linux and darwin:\n%s", len(runs), block)
	}
	for _, r := range runs {
		if !strings.Contains(r[1], " GOLANGCI_LINT_CACHE={{.ROOT}}/.tools/") {
			t.Errorf("golangci-lint run is not given a cache of the clone's own: %q", r[0])
		}
		if !strings.Contains(r[1], " TMPDIR={{.OUT}} ") {
			t.Errorf("golangci-lint run is not given TMPDIR={{.OUT}}, so it locks a file in the machine's temp folder: %q", r[0])
		}
		if !strings.Contains(r[2], "--allow-parallel-runners") {
			t.Errorf("golangci-lint run is not given --allow-parallel-runners: %q", r[0])
		}
	}
}

// A branch that changes .golangci.yml or a gate file lints its changed folders in the push hook,
// as any branch does: the whole tree under the new config is the hosted static job's, which lints
// every line on that change. Only a full push (main, a v* tag, SKEIN_PREPUSH=full) lints it all;
// the whole-tree pass on a branch took 119 to 244 s at the fleet's load against the member's 30 s.
func TestABranchLintsOnlyItsChangedFolders(t *testing.T) {
	t.Parallel()
	taskfile := read(t, "Taskfile.yml")
	m := regexp.MustCompile(`(?m)^  LINTALL: (.*)$`).FindStringSubmatch(taskfile)
	if m == nil {
		t.Fatal("the Taskfile has no LINTALL")
	}
	if !strings.Contains(m[1], ".FULL") || strings.Contains(m[1], "CHANGED") {
		t.Errorf("LINTALL reads more than a full push: %s", m[1])
	}
}
