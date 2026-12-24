package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// widest runs a planted tier of four members as every tier runs, in held's child go-task,
// under SKEIN_GATES=2, in a plant of the clone's Taskfile edited by edit, and is the most
// that ran at once.
func widest(t *testing.T, edit func(string) string) (int, string) {
	t.Helper()
	dir := filepath.ToSlash(t.TempDir()) // the tasks' shell reads a backslash as its own
	tasks := "  wide:\n    cmds: [{task: held, vars: {RUN: tier-wide, TAKE: ''}}]\n  tier-wide:\n    deps: [w1, w2, w3, w4]\n"
	ids := []string{"w1", "w2", "w3", "w4"}
	for _, id := range ids {
		// each counts the members running beside it, keeps the count, and gives its place back
		// in a file of its own: two appending to one at once can write both digits before either line end
		tasks += "  " + id + ":\n    cmds: ['mkdir " + dir + "/run." + id + " && echo $(ls -d " + dir + "/run.* | wc -l) > " + dir +
			"/seen." + id + "; sleep 0.4; rmdir " + dir + "/run." + id + "']\n"
	}
	p := newPlant(t, spec{edit: edit, tasks: tasks})
	out, _ := p.run(t, append(testkit.Clean(os.Environ()), "SKEIN_GATES=2"), "wide")
	most := 0
	for _, id := range ids {
		if v, err := strconv.Atoi(strings.TrimSpace(textOf(t, filepath.Join(dir, "seen."+id)))); err == nil {
			most = max(most, v)
		}
	}
	return most, out
}

// Test (carried from main's repo test of the same name; the hub's ruling of 08:16Z,
// 4 Dec): every tier runs in a child go-task capped at SKEIN_GATES tasks at once (6 when
// unset, main's fixed width), so a loaded box is not handed a dozen members at once. The
// control takes the cap off the child, and the four members run wider than two.
//
// What it costs when this fails: a push or a proof starts every member at once on a box
// already at load 90, and its tests time out for the machine's sake, not the tree's.
func TestTheGatesRunNoWiderThanTheirWidth(t *testing.T) {
	t.Parallel()
	text := read(t, "Taskfile.yml")
	if !strings.Contains(text, "  WIDTH: '{{default \"6\" .SKEIN_GATES}}'\n") || !strings.Contains(text, " --concurrency {{.WIDTH}} ") {
		t.Fatal("the child go-task has no --concurrency {{.WIDTH}} from SKEIN_GATES, 6 when unset")
	}
	for l := range strings.SplitSeq(text, "\n") {
		if strings.Contains(l, "{{shellQuote .TASK_EXE}}") && !strings.Contains(l, "CHILD:") {
			t.Errorf("a go-task run outside CHILD, so outside the cap: %s", strings.TrimSpace(l))
		}
	}
	if most, out := widest(t, nil); most != 2 {
		t.Errorf("four members under SKEIN_GATES=2 ran %d at once, want 2:\n%s", most, out)
	}
	uncapped := func(s string) string { return strings.Replace(s, " --concurrency {{.WIDTH}}", "", 1) }
	if most, out := widest(t, uncapped); most <= 2 {
		t.Errorf("the control, the child with no cap, ran %d at once, so the test cannot tell the cap from its absence:\n%s", most, out)
	}
}
