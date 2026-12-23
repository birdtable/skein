package claude

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder is untrusted only where every home was read and none
// trusts its repository's root; a home that trusts it, or one that can't be
// read, makes it no finding, since a guess here pages a person at night.
//
// What it costs when this fails: an agent sat at Claude's trust dialog reads
// as crashed, or a trusted one pages the operator for nothing.
func TestAFolderNoHomeTrustsIsUntrusted(t *testing.T) {
	repo := t.TempDir()
	// testkit.Clean: under the pre-push hook, GIT_DIR names the pushing
	// repository, and init would write there.
	initRepo := exec.Command("git", "init", "-q", repo)
	initRepo.Env = testkit.Clean(os.Environ())
	if out, err := initRepo.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "agents", "hub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	home := func(body string) Home {
		d := t.TempDir()
		if body != "" {
			if err := os.WriteFile(filepath.Join(d, ".claude.json"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return Home{Label: filepath.Base(d), Dir: d}
	}
	trusts := `{"projects":{"` + ProjectKey(root) + `":{"hasTrustDialogAccepted":true}}}`
	other := `{"projects":{"/elsewhere":{"hasTrustDialogAccepted":true},"` + ProjectKey(root) + `":{"hasTrustDialogAccepted":false}}}`
	ctx := context.Background()
	if got := Untrusted(ctx, gitread.DefaultBranch{}, []Home{home(other), home(`{}`)}, sub); got != root {
		t.Errorf("no home trusts it: %q, want %q", got, root)
	}
	if got := Untrusted(ctx, gitread.DefaultBranch{}, []Home{home(other), home(trusts)}, sub); got != "" {
		t.Errorf("one home trusts it: %q", got)
	}
	if got := Untrusted(ctx, gitread.DefaultBranch{}, []Home{home(other), home("")}, sub); got != root {
		t.Errorf("a home with no .claude.json trusts nothing: %q", got)
	}
	torn := home(`{"projects":`)
	if got := Untrusted(ctx, gitread.DefaultBranch{}, []Home{home(other), torn}, sub); got != "" {
		t.Errorf("a home that can't be read: %q", got)
	}
	plain := isolate.TempDir(t)
	if got := Untrusted(ctx, gitread.DefaultBranch{}, []Home{home(other)}, plain); got != "" {
		t.Errorf("status reads a folder in no repository as waiting on nobody: %q", got)
	}
	if got := UntrustedAdded(ctx, gitread.DefaultBranch{}, []Home{home(other)}, plain); got != plain {
		t.Errorf("a start trusts a folder in no repository by its own key: %q, want %q", got, plain)
	}
	if v, err := ParseTrusted([]byte(trusts), root, root); v != spec.Yes || err != nil {
		t.Errorf("trusted: %v %v", v, err)
	}
	if v, err := ParseTrusted([]byte(`{"projects":`), root, root); v != spec.Unread || err == nil {
		t.Errorf("a torn file: %v %v", v, err)
	}
}

// #130, as Claude 2.1.335 reads it: a folder in no repository takes
// the trust of any folder above it, and a repository's folder takes it only
// up to the repository's root, so a repository's root is trusted by its own
// key alone, however trusted the folder that holds it.
//
// What it costs when this fails: skein reads the roster's clone as trusted
// because the folder above it is, writes nothing, and every fresh start of
// every agent sits at "Adding a new directory" until a person answers it.
func TestATrustedParentFolderTrustsOnlyUpToTheRepositoryRoot(t *testing.T) {
	parent := `{"projects":{"/box/acme/agents":{"hasTrustDialogAccepted":true},"/box/acme/agents/hub":{"hasTrustDialogAccepted":false},"/box/acme/repos/shop":{"hasTrustDialogAccepted":true}}}`
	for _, c := range []struct {
		root, upTo string
		want       spec.Tri
	}{
		{"/box/acme/agents/builder/scratch", "", spec.Yes},
		{"/box/acme/agents/hub", "", spec.Yes},
		{"/box/acme/agents", "", spec.Yes},
		{"/box/acme", "", spec.No},
		{"/box/acme/agents/builder", "/box/acme/agents/builder", spec.No},
		{"/box/acme/agents/hub", "/box/acme/agents/hub", spec.No},
		{"/box/acme/repos/shop", "/box/acme/repos/shop", spec.Yes},
		{"/box/acme/repos/shop/web", "/box/acme/repos/shop", spec.Yes},
		{"/box/acme/repos/other", "/box/acme/repos/other", spec.No},
	} {
		if v, err := ParseTrusted([]byte(parent), c.root, c.upTo); v != c.want || err != nil {
			t.Errorf("%s up to %q: %v %v, want %v", c.root, c.upTo, v, err, c.want)
		}
	}
}

// #168's e2e, and Claude 2.1.335: Claude asks for a repository under a trusted folder,
// whether that folder is a repository's or a plain one, and takes the trust
// of a plain folder above a folder in no repository.
//
// What it costs when this fails: status reads an agent as trusted while its
// claude sits at the trust dialog, and nobody is told which folder to trust.
func TestARepositoryTakesNoTrustFromAbove(t *testing.T) {
	box := t.TempDir()
	outer, nested, plain := filepath.Join(box, "outer"), filepath.Join(box, "outer", "vendor", "inner"), filepath.Join(box, "agents", "builder")
	scratch := filepath.Join(box, "agents", "builder-2", "scratch")
	for _, d := range []string{filepath.Join(outer, ".git"), filepath.Join(nested, ".git"), filepath.Join(plain, ".git"), scratch} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	trusts := `{"projects":{"` + ProjectKey(outer) + `":{"hasTrustDialogAccepted":true},"` + ProjectKey(filepath.Join(box, "agents")) + `":{"hasTrustDialogAccepted":true}}}`
	home := Home{Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(home.Dir, ".claude.json"), []byte(trusts), 0o600); err != nil {
		t.Fatal(err)
	}
	for root, want := range map[string]spec.Tri{outer: spec.Yes, nested: spec.No, plain: spec.No, scratch: spec.Yes} {
		if v, err := Trusted(home, root); v != want || err != nil {
			t.Errorf("%s: %v %v, want %v", root, v, err, want)
		}
	}
	for dir, want := range map[string]string{nested: nested, filepath.Join(nested, "src"): nested, plain: plain, outer: outer, scratch: ""} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if got := Boundary(dir); got != want {
			t.Errorf("Boundary(%s) = %q, want %q", dir, got, want)
		}
	}
}

// A launcher that checks the exact folder reads the folder's own key,
// where the runtime itself would take a trusted folder above a plain one.
//
// What it costs when this fails: doctor calls a worktree trusted because its
// parent is, and the launcher refuses the start doctor said was fine.
func TestTrustedExactReadsTheFoldersOwnKeyAlone(t *testing.T) {
	t.Parallel()
	box := isolate.TempDir(t)
	parent, child := filepath.Join(box, "agents"), filepath.Join(box, "agents", "builder")
	home := Home{Label: "work", Dir: isolate.TempDir(t)}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home.Dir, ".claude.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(dir string, want spec.Tri) {
		t.Helper()
		if v, err := TrustedExact(home, dir); v != want || err != nil {
			t.Errorf("%s: %v %v, want %v", dir, v, err, want)
		}
	}
	write(`{"projects":{"` + ProjectKey(parent) + `":{"hasTrustDialogAccepted":true}}}`)
	check(child, spec.No)
	check(parent, spec.Yes)
	write(`{"projects":{"` + ProjectKey(child) + `":{"hasTrustDialogAccepted":true}}}`)
	check(child, spec.Yes)
	write("not json")
	if v, err := TrustedExact(home, child); v != spec.Unread || err == nil {
		t.Errorf("a record that is not JSON: %v %v, want unread with a reason", v, err)
	}
	if v, err := (homeCaps{}).TrustedFolder([]Home{home}, "other", child); v != spec.Unread || err == nil {
		t.Errorf("a home no label names: %v %v, want unread with a reason", v, err)
	}
}
