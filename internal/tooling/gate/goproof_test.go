package main

import (
	"strings"
	"testing"
)

// Test (#3839, carried from scripts/check-linux's recipe): the Linux proof's go tier keeps
// the tree's results, reads main's tree's stored ones, running main's go tier first in a tree
// of its own where there are none, and is judged by gate compare against them, not by go
// test's exit. The control is the member with its compare taken out, which the check refuses.
//
// What it costs when this fails: a test red on main as well reddens every tree's proof, or a
// red the tree brings passes because main was never read.
func TestTheLinuxGoTierIsJudgedAgainstMainsStoredResults(t *testing.T) {
	t.Parallel()
	check := func(tf string) []string {
		i := strings.Index(tf, "  go-proof:\n")
		if i < 0 {
			return []string{"no go-proof task"}
		}
		body := tf[i:]
		body = body[:strings.Index(body[1:], "\n  go-all:")+1]
		var miss []string
		at := -1
		for _, step := range []string{`go --results`, `baseline "$m" --results`, `git worktree add -q --detach "$w" origin/main`, `--tree "$m"`, `{{.G}} compare {{shellQuote .RESULTS}}`} {
			j := strings.Index(body, step)
			if j < at {
				miss = append(miss, step)
				continue
			}
			at = j
		}
		if !strings.Contains(body, `./... || true; }`) {
			miss = append(miss, "go test's exit left to compare")
		}
		return miss
	}
	tf := read(t, "Taskfile.yml")
	if miss := check(tf); len(miss) > 0 {
		t.Errorf("go-proof does not do, in order: %v", miss)
	}
	if !strings.Contains(tf, "stages go:go-proof,linked-tmp") || !strings.Contains(tf, "IDS: 'go-proof linked-tmp race") {
		t.Error("proof-go does not run and time go-proof as its go tier")
	}
	cut := strings.Replace(tf, "&&\n            {{.G}} compare", "", 1)
	if cut == tf || len(check(cut)) == 0 {
		t.Error("the control: go-proof without its compare passed the check")
	}
}
