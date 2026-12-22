package jobs

import (
	"os"
	"testing"

	"github.com/birdtable/go-proc/proc"
)

// A job's tree holds what its processes started, and not a process whose
// parent's pid was given out again to one of the job's: that one is older
// than its parent.
//
// What it costs when this fails: on Windows a job's peak memory counts
// another program's.
func TestAJobsTreeTakesInNoStranger(t *testing.T) {
	t.Parallel()
	self, parent := os.Getpid(), os.Getppid()
	young, err := proc.StartOf(self)
	if err != nil {
		t.Fatal(err)
	}
	old, err := proc.StartOf(parent)
	if err != nil {
		t.Fatal(err)
	}
	if !young.Time().After(old.Time()) {
		t.Fatalf("this process started at %v and its parent at %v, so this proves nothing", young.Time(), old.Time())
	}
	if below := treeBelow(map[int]proc.Proc{parent: {PID: parent, Born: old}, self: {PID: self, PPID: parent, Born: young}}, parent); !below[self] {
		t.Error("a process is not in its own parent's tree")
	}
	if below := treeBelow(map[int]proc.Proc{self: {PID: self, Born: young}, parent: {PID: parent, PPID: self, Born: old}}, self); below[parent] {
		t.Error("a process older than the job's is in its tree")
	}
}
