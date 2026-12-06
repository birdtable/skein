package location

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// osDisk reads the test's temp folders as the file adapter reads a live
// worktree.
type osDisk struct{}

func (osDisk) ReadDir(dir string) ([]fs.DirEntry, error) { return os.ReadDir(dir) }
func (osDisk) Readlink(path string) (string, error)      { return os.Readlink(path) }

// reaches is the roster's own rule, as the doctor command hands it in.
func reaches(target string, protected []Protected) (string, bool) {
	held := make([]roster.Protected, 0, len(protected))
	for _, p := range protected {
		held = append(held, roster.Protected{Name: p.Name, Path: p.Path})
	}
	for _, f := range roster.CheckLocation([]roster.Place{{Key: "link", Path: target}}, held) {
		return f.Protected.Name, true
	}
	return "", false
}

// tree makes the skein folder, with its hooks, and two worktrees beside it
// under one temp folder: a clean one, whose only link points at a sibling
// folder, and one that has grown a link to the skein folder, a relative
// link into its hooks, and a copy of the hooks.
func tree(t *testing.T) (protected []Protected, clean, grown string) {
	t.Helper()
	root := t.TempDir()
	skein := filepath.Join(root, "skein")
	hooks := filepath.Join(skein, "hooks")
	clean = filepath.Join(root, "agents", "builder-1")
	grown = filepath.Join(root, "agents", "builder-2")
	for _, d := range []string{hooks, filepath.Join(root, "work"), filepath.Join(clean, "src"), filepath.Join(grown, "a", "b"), filepath.Join(grown, "hooks"), filepath.Join(grown, ".git", "hooks")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(hooks, "pre-push"), filepath.Join(hooks, "pre-commit"), filepath.Join(grown, "hooks", "pre-push"), filepath.Join(grown, "hooks", "pre-commit"), filepath.Join(clean, "src", "main.go"), filepath.Join(grown, ".git", "hooks", "pre-push")} {
		if err := os.WriteFile(f, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		filepath.Join(clean, "work"):         filepath.Join(root, "work"),
		filepath.Join(grown, "sk"):           skein,
		filepath.Join(grown, "a", "b", "hk"): filepath.Join("..", "..", "..", "..", "skein", "hooks"),
	}
	for at, to := range links {
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	return []Protected{{Name: "the skein folder", Path: skein}, {Name: "the hooks", Path: hooks}}, clean, grown
}

// A worktree holding a symlink to the skein folder is listed with the path
// and the fix, the path named under the worktree as given though its folder
// sits under a link (macOS's temp folders do); a clean worktree is not
// (11.5, #1831).
func TestAGrownWorktreeIsListedAndACleanOneIsNot(t *testing.T) {
	t.Parallel()
	protected, clean, grown := tree(t)
	r := Check(osDisk{}, reaches, []Agent{{"builder-1", clean}, {"builder-2", grown}}, protected)
	if len(r.Unread) != 0 {
		t.Errorf("unread: %v", r.Unread)
	}
	got := map[string]Finding{}
	for _, f := range r.Findings {
		if f.Agent != "builder-2" {
			t.Errorf("a clean worktree is listed: %+v", f)
		}
		rel, err := filepath.Rel(grown, f.Path)
		if err != nil {
			t.Fatal(err)
		}
		if _, dup := got[rel]; dup {
			t.Errorf("%s is listed twice", rel)
		}
		got[rel] = f
	}
	for rel, want := range map[string][]string{
		"sk":                          {"a link that reaches the skein folder", "rm "},
		filepath.Join("a", "b", "hk"): {"a link that reaches the skein folder", "rm "},
		"hooks":                       {"a copy of the hooks", "rm -r "},
	} {
		f, ok := got[rel]
		if !ok {
			t.Errorf("%s is not listed: %+v", rel, r.Findings)
			continue
		}
		if !strings.Contains(f.Text, want[0]) || !strings.Contains(f.Text, f.Path) {
			t.Errorf("%s: %q, want it to say %q and name the path", rel, f.Text, want[0])
		}
		if !strings.HasSuffix(f.Fix, ": "+want[1]+f.Path) {
			t.Errorf("%s: the fix is %q, want it to end %q", rel, f.Fix, want[1]+f.Path)
		}
	}
	if len(got) != 3 {
		t.Errorf("%d findings, want 3 (.git is not walked): %+v", len(got), r.Findings)
	}
}

// A worktree that cannot be read is unread, never clean.
func TestAMissingWorktreeIsUnread(t *testing.T) {
	t.Parallel()
	protected, _, _ := tree(t)
	r := Check(osDisk{}, reaches, []Agent{{"builder-3", filepath.Join(t.TempDir(), "gone")}}, protected)
	if len(r.Findings) != 0 || len(r.Unread) != 1 || r.Unread[0].Agent != "builder-3" {
		t.Errorf("got %+v, want one unread for builder-3", r)
	}
}

// A folder of the worktree the walk cannot open is told as unread, and the
// walk goes on: the link beside it is still found.
func TestAFolderItCannotOpenIsUnreadAndTheWalkGoesOn(t *testing.T) {
	t.Parallel()
	protected, _, grown := tree(t)
	shut := filepath.Join(grown, "a", "shut")
	if err := os.Mkdir(shut, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(shut, 0o755); err != nil { // so the temp folder can be removed
			t.Error(err)
		}
	})
	r := Check(osDisk{}, reaches, []Agent{{"builder-2", grown}}, protected)
	if len(r.Unread) != 1 || filepath.Base(r.Unread[0].Path) != "shut" {
		t.Errorf("unread: %+v, want the shut folder alone", r.Unread)
	}
	if len(r.Findings) != 3 {
		t.Errorf("%d findings, want the 3 beside the shut folder: %+v", len(r.Findings), r.Findings)
	}
}
