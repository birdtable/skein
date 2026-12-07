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
		if strings.Contains(r[1], "GOLANGCI_LINT_CACHE=") {
			t.Errorf("golangci-lint run is given a cache of its own, so every fresh tree lints cold: %q", r[0])
		}
		if !strings.Contains(r[1], " TMPDIR={{.OUT}} ") {
			t.Errorf("golangci-lint run is not given TMPDIR={{.OUT}}, so it locks a file in the machine's temp folder: %q", r[0])
		}
		if !strings.Contains(r[2], "--allow-parallel-runners") {
			t.Errorf("golangci-lint run is not given --allow-parallel-runners: %q", r[0])
		}
	}
}

// The push hook's lint holds itself to a share of the machine: each golangci-lint run is given
// --concurrency 2, the two running side by side, and go vet -p 2, since the hook runs outside any slot.
//
// What it costs when this fails: every builder's push lints on every core at once, and a machine
// its builders share stalls at a load past its cores, timing out their tests.
func TestThePushLintHoldsItselfToAShareOfTheMachine(t *testing.T) {
	t.Parallel()
	block := taskBlock(read(t, "Taskfile.yml"), "lint")
	if block == "" {
		t.Fatal("the Taskfile has no lint task")
	}
	runs := 0
	for stmt := range strings.SplitSeq(block, ";") {
		if _, after, ok := strings.Cut(stmt, "{{.GOLANGCI}} run"); ok {
			runs++
			if !strings.Contains(after, " --concurrency 2 ") {
				t.Errorf("golangci-lint run is not given --concurrency 2: %q", strings.TrimSpace(stmt))
			}
		}
	}
	if runs != 2 {
		t.Errorf("task lint runs golangci-lint %d times, want one for each of linux and darwin", runs)
	}
	if vet := regexp.MustCompile(`go vet( -p \d+)? \$h`).FindString(block); vet != "go vet -p 2 $h" {
		t.Errorf("task lint's go vet is %q, want %q", vet, "go vet -p 2 $h")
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
