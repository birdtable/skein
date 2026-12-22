package location

import (
	"path/filepath"
	"strings"
	"testing"
)

// An agent's worktree, working dir or add_dirs entry that is a protected
// folder, holds one or lies inside one is refused with both paths named; a
// sibling whose name begins with the protected folder's passes, since paths
// are compared folder by folder, not as text.
//
// What it costs when this fails: an agent is handed the skein folder or the
// hooks as its own, and can rewrite the guards that hold it (11.5); or a
// folder that only shares a name's start is refused, and a roster that is
// right does not start.
func TestCheck(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/home/someone")
	skein := Protected{Name: "the skein folder", Path: filepath.Join(root, "skein")}
	hooks := Protected{Name: "the hooks", Path: filepath.Join(root, "skein", "hooks")}
	protected := []Protected{skein, hooks}
	for _, c := range []struct {
		name  string
		place Place
		want  []string // each finding, in order: the protected name and how the place reaches it
	}{
		{"an add_dirs entry that is the skein folder", Place{"add_dirs", filepath.Join(root, "skein")}, []string{"is the skein folder", "holds the hooks"}},
		{"a dir that holds it", Place{"dir", root}, []string{"holds the skein folder", "holds the hooks"}},
		{"a worktree inside the hooks", Place{"worktree", filepath.Join(root, "skein", "hooks", "x")}, []string{"lies inside the skein folder", "lies inside the hooks"}},
		{"the same folder written with a trailing dot", Place{"add_dirs", filepath.Join(root, "skein") + string(filepath.Separator) + "."}, []string{"is the skein folder", "holds the hooks"}},
		{"a sibling folder", Place{"add_dirs", filepath.Join(root, "work")}, nil},
		{"a sibling whose name begins with skein", Place{"add_dirs", filepath.Join(root, "skein-old")}, nil},
		{"a sibling inside a name that begins with skein", Place{"worktree", filepath.Join(root, "skeins", "a")}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := Check([]Place{c.place}, protected)
			if len(got) != len(c.want) {
				t.Fatalf("%d findings, want %d: %v", len(got), len(c.want), got)
			}
			for i, f := range got {
				if !strings.HasSuffix(c.want[i], " "+f.Protected.Name) || !strings.Contains(f.Text, " "+c.want[i]+", ") {
					t.Errorf("finding %d: %s, want it to say %q", i, f.Text, c.want[i])
				}
				if !strings.Contains(f.Text, c.place.Path) || !strings.Contains(f.Text, f.Protected.Path) || !strings.Contains(f.Text, c.place.Key) {
					t.Errorf("the finding does not name both paths and the key: %s", f.Text)
				}
			}
		})
	}
	if got := Check(nil, protected); got != nil {
		t.Errorf("no places: %v", got)
	}
}
