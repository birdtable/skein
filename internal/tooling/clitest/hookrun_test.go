package clitest

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A hook's run is its exit, its output and the CPU time the system counted
// for it, and one ended from outside is told from one that ended by itself.
//
// What it costs when this fails: the started budget sums hooks at 0 CPU, and
// a hook that grows dearer changes no figure.
func TestAHookRunSaysWhatItCost(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	h := StartHook(t, Binary(t), dir, nil, "", "--version")
	r, took, cpu := h.Wait()
	if r.Code != 0 || r.Stdout == "" || took <= 0 || cpu <= 0 {
		t.Errorf("skein --version: exit %d, %q, took %s, CPU %s", r.Code, r.Out(), took, cpu)
	}
	waiting := StartHook(t, Binary(t), dir, nil, "", "hook", "claude", "Stop", "wait")
	waiting.End()
	if r, _, _ := waiting.Wait(); r.Code != -1 {
		t.Errorf("a wait that was ended: exit %d, want -1", r.Code)
	}
}
