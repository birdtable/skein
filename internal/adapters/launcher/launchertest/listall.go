package launchertest

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ListAll is the listall row: a launcher that can list every
// project's sessions lists the session skein started once, not twice, and
// the one it did not start as well, for the machine cap counts both (R2:
// listed and left alone). It is exported so a test can show the row fails
// a launcher that hides the outside session or lists one twice. A launcher
// that LeavesOutside is held to that instead: ListAll has skein's alone, and
// Outside names the other.
func ListAll(t testing.TB, c Case) {
	t.Helper()
	al, ok := c.Launcher.(spec.AllLister)
	if !ok {
		t.Skip("this launcher lists no project but the one asked for, so the machine cap leaves its sessions unread")
	}
	if c.Outside == nil {
		t.Skip("this launcher hosts no session a test can make outside skein")
	}
	h := started(t, c)
	const theirs = "scratch"
	if err := c.Outside(t.Context(), theirs); err != nil {
		t.Fatalf("a session skein did not start: %v", err)
	}
	all, err := al.ListAll(t.Context())
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	var mine, outside int
	for _, l := range all {
		switch l.Handle.Key {
		case h.Key:
			mine++
			if l.Project != Project {
				t.Errorf("ListAll labels %s for project %q, want %q", h.Key, l.Project, Project)
			}
		case theirs:
			outside++
		default:
			if c.LeavesOutside {
				outside++
			}
		}
	}
	if mine != 1 {
		t.Errorf("ListAll holds the session skein started %d times, want once: %+v", mine, all)
	}
	if c.LeavesOutside {
		if outside != 0 {
			t.Errorf("ListAll holds a session skein did not start, which this launcher says it leaves out: %+v", all)
		}
		outs, err := c.Launcher.Outside(t.Context(), Project)
		if err != nil || !slices.ContainsFunc(outs, func(o spec.Outside) bool { return o.Name == theirs }) {
			t.Errorf("Outside(%s): %+v, %v; want %s, which ListAll leaves out", Project, outs, err, theirs)
		}
		return
	}
	if outside != 1 {
		t.Errorf("ListAll holds the session skein did not start %d times, want once: %+v", outside, all)
	}
}
