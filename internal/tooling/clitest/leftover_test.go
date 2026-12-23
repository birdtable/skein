package clitest

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-files/filestest"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A program that ends when interrupted and leaves a child running, as an
// Engine that exited before a program it started did, is ended by Stop with the child,
// and Stop names the child, which start's cleanup turns into a red test.
//
// What it costs when this fails: a program a test's Engine started outlives
// the suite and holds its memory for hours, with nothing red to say so.
func TestStopEndsAChildTheLeaderLeftAndNamesIt(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	fifo := filepath.Join(dir, "up")
	filestest.Pipe(t, fifo, 0o600)
	prog := filepath.Join(dir, "leaky")
	// A job started with & ignores SIGINT in a script, so only the leader
	// ends on the interrupt.
	isolate.WriteProgram(t, prog, []byte("#!/bin/sh\ntrap 'exit 0' INT\nsleep 60 &\necho up > "+fifo+"\nwhile :; do sleep 0.1; done\n"), 0o700)
	out, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	tree, err := proc.Start(proc.Detached{Path: prog, Dir: dir, Env: testkit.Clean(os.Environ()), Output: out})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	p := &Process{tree: tree, output: out.Name(), done: make(chan struct{})}
	t.Cleanup(func() { _ = proc.Stop(tree.ID) })
	// The program says so on the fifo once its child runs; the read waits
	// for that.
	if _, err := os.ReadFile(fifo); err != nil {
		t.Fatalf("the program's fifo: %v", err)
	}
	p.Stop()
	if len(p.left) == 0 {
		t.Fatal("Stop did not name the child the leader left running")
	}
	// Read, never ended: a pid given again is another program's.
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for _, n := range p.left {
		for by := time.Now().Add(time.Second); !n.Gone(); <-tick.C {
			if time.Now().After(by) {
				t.Fatalf("child %d still ran after Stop", n.PID)
			}
		}
	}
}
