package spec

import "testing"

// A worktree is clean only when both its counts were read and are
// 0. A count not read leaves it unread, never clean, and anything dirty or
// unpushed is not clean whatever else was read.
func TestAWorktreeIsCleanOnlyWhenBothCountsAreRead(t *testing.T) {
	n := func(v int) *int { return &v }
	for _, c := range []struct {
		name string
		w    Worktree
		want Tri
	}{
		{"read and 0", Worktree{Branch: "main", Dirty: n(0), Unpushed: n(0)}, Yes},
		{"nothing read", Worktree{}, Unread},
		{"unpushed not read", Worktree{Branch: "skein/builder-2", Dirty: n(0), Why: "the branch has no upstream"}, Unread},
		{"dirty not read", Worktree{Unpushed: n(0)}, Unread},
		{"dirty", Worktree{Dirty: n(2), Unpushed: n(0), Paths: []string{"a.go", "b.go"}}, No},
		{"unpushed", Worktree{Dirty: n(0), Unpushed: n(1)}, No},
		{"dirty, unpushed not read", Worktree{Dirty: n(1)}, No},
	} {
		if got := c.w.Clean(); got != c.want {
			t.Errorf("%s: Clean is %d, want %d", c.name, got, c.want)
		}
	}
}
