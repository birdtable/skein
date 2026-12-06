package dir_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/template/dir"
	"github.com/birdtable/skein/internal/adapters/template/templatetest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fixture is a Root holding builder at v1, with a file in a subfolder.
func fixture(t *testing.T) *dir.Template {
	t.Helper()
	root := isolate.TempDir(t)
	for p, body := range map[string]string{
		"builder/v1/CLAUDE.md":              "# builder\n",
		"builder/v1/skills/review/SKILL.md": "review\n",
	} {
		dst := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &dir.Template{Root: root, Stage: isolate.TempDir(t)}
}

// The dir adapter passes the Template slot's contract, the fake's too.
//
// What it costs when this fails: a project's template is fetched, checked or
// compared otherwise than the app's tests, on the fake, said it would be.
func TestTheDirKeepsTheTemplateContract(t *testing.T) {
	t.Parallel()
	templatetest.Run(t, func(t *testing.T) templatetest.Case {
		t.Helper()
		return templatetest.Case{Template: fixture(t), Name: "builder", Version: "v1", Missing: "reviewer", File: "skills/review/SKILL.md"}
	})
}

// A fixture folder fetches with an empty commit, which its manifest records,
// and verifies; a file missing, tampered with or added after the fetch is a
// verify error naming it, even with the folder's own digest.
//
// What it costs when this fails: a template changed or cut short on disk is
// copied into a project as though it were the one the roster pinned.
func TestTheDirVerifiesEachFileAgainstItsManifest(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, want string
		change     func(t *testing.T, root string)
	}{
		{"untouched", "", func(*testing.T, string) {}},
		{"a missing file", "skills/review/SKILL.md is missing", func(t *testing.T, root string) {
			t.Helper()
			if err := os.Remove(filepath.Join(root, "skills", "review", "SKILL.md")); err != nil {
				t.Fatal(err)
			}
		}},
		{"a tampered file", "CLAUDE.md changed since the fetch", func(t *testing.T, root string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# someone else\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"an added file", "extra.md is not in its manifest", func(t *testing.T, root string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(root, "extra.md"), []byte("x\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			tpl := fixture(t)
			f, err := tpl.Fetch("builder", "v1")
			if err != nil {
				t.Fatal(err)
			}
			if f.Commit != "" {
				t.Errorf("a plain folder's commit: %q, want none", f.Commit)
			}
			b, err := os.ReadFile(filepath.Join(f.Path, dir.Manifest))
			if err != nil {
				t.Fatal(err)
			}
			var m struct {
				Commit *string           `json:"commit"`
				Files  map[string]string `json:"files"`
			}
			if err := json.Unmarshal(b, &m); err != nil || m.Commit == nil || *m.Commit != "" || len(m.Files) != 2 {
				t.Errorf("the manifest: %s, %v; want an empty commit and two files", b, err)
			}
			c.change(t, f.Path)
			err = tpl.Verify(f, f.Digest)
			switch {
			case c.want == "" && err != nil:
				t.Errorf("Verify: %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("Verify: %v, want it to say %q", err, c.want)
			}
		})
	}
}

// A name or version that would reach outside Root, and a template folder
// holding a link, are refused before anything is staged as a template.
//
// What it costs when this fails: a roster's template name of "../.." copies
// a home folder into a project, or a link carries a file from outside it.
func TestTheDirRefusesWhatReachesOutsideItsRoot(t *testing.T) {
	t.Parallel()
	tpl := fixture(t)
	for _, nv := range [][2]string{{"..", "v1"}, {"builder", "../builder/v1"}, {"", "v1"}, {"builder", ""}} {
		if f, err := tpl.Fetch(nv[0], nv[1]); err == nil {
			t.Errorf("Fetch(%q, %q) gave %+v, want a refusal", nv[0], nv[1], f)
		}
	}
	if _, err := tpl.Fetch("reviewer", "v1"); !errors.Is(err, dir.ErrUnknown) {
		t.Errorf("a template Root does not hold: %v", err)
	}
	outside := filepath.Join(isolate.TempDir(t), "hosts")
	if err := os.WriteFile(outside, []byte("not the template's\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(tpl.Root, "builder", "v1", "hosts")); err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.Fetch("builder", "v1"); err == nil || !strings.Contains(err.Error(), "hosts is not a regular file") {
		t.Errorf("a template holding a link: %v", err)
	}
}
