// Package templatetest is the Template slot's contract (rule 12): the cases every filler of spec.Template passes, the fake and each
// adapter alike, so one that answers differently fails here rather than in
// a project. An adapter's test hands Run a fresh Template and a template it
// holds, with a file the case may change.
package templatetest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Case is what Run needs of a filler: the template under test, a name and
// version it serves, a name it does not, and the slash path of a file the
// fetched template holds.
type Case struct {
	Template      spec.Template
	Name, Version string
	Missing       string
	File          string
}

// Run is the contract, each case against a fresh Case from fresh.
func Run(t *testing.T, fresh func(t *testing.T) Case) {
	t.Helper()
	for _, c := range []struct {
		name string
		run  func(t *testing.T, c Case)
	}{
		{"a fetch stages the template with its digest", fetchStages},
		{"a fetch of a template it does not serve fails", fetchMissing},
		{"verify takes the template's own digest and refuses another", verify},
		{"diff of a template against itself is empty", diffSelf},
		{"diff names a changed, an added and a removed file", diffDrift},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, fresh(t)) })
	}
}

func fetchStages(t *testing.T, c Case) {
	t.Helper()
	f := fetch(t, c)
	if f.Path == "" || f.Digest == "" {
		t.Fatalf("Fetch gave %+v, want a folder and its digest", f)
	}
	if _, err := os.Stat(filepath.Join(f.Path, filepath.FromSlash(c.File))); err != nil {
		t.Errorf("the fetched folder lacks %s: %v", c.File, err)
	}
}

func fetchMissing(t *testing.T, c Case) {
	t.Helper()
	if f, err := c.Template.Fetch(c.Missing, c.Version); err == nil {
		t.Errorf("Fetch(%s, %s) gave %+v, want an error", c.Missing, c.Version, f)
	}
}

func verify(t *testing.T, c Case) {
	t.Helper()
	f := fetch(t, c)
	if err := c.Template.Verify(f, f.Digest); err != nil {
		t.Errorf("Verify with its own digest: %v", err)
	}
	if err := c.Template.Verify(f, wrong(f.Digest)); err == nil {
		t.Errorf("Verify took a wrong digest for %s", f.Path)
	}
	edit(t, f, c.File, "changed after the fetch\n")
	if err := c.Template.Verify(f, f.Digest); err == nil {
		t.Errorf("Verify took a folder changed after its fetch")
	}
}

func diffSelf(t *testing.T, c Case) {
	t.Helper()
	f := fetch(t, c)
	if d, err := c.Template.Diff(f, f); err != nil || len(d) != 0 {
		t.Errorf("Diff of a folder with itself: %+v, %v", d, err)
	}
}

func diffDrift(t *testing.T, c Case) {
	t.Helper()
	current, copied := fetch(t, c), fetch(t, c)
	edit(t, copied, c.File, "the project's own edit\n")
	edit(t, copied, "only-in-the-copy.txt", "added\n")
	edit(t, current, "only-in-the-template.txt", "new upstream\n")
	d, err := c.Template.Diff(copied, current)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]spec.Drift{}
	for _, x := range d {
		got[x.Path] = x
	}
	if len(d) != 3 {
		t.Errorf("Diff gave %d drifts, want 3: %+v", len(d), d)
	}
	if x := got[c.File]; x.Want == "" || x.Have == "" || x.Want == x.Have {
		t.Errorf("the changed file: %+v, want both digests, differing", x)
	}
	if x, ok := got["only-in-the-copy.txt"]; !ok || x.Want != "" || x.Have == "" {
		t.Errorf("the file only the copy has: %+v, want Want empty", x)
	}
	if x, ok := got["only-in-the-template.txt"]; !ok || x.Have != "" || x.Want == "" {
		t.Errorf("the file only the template has: %+v, want Have empty", x)
	}
}

// fetch is c's template, fetched.
func fetch(t *testing.T, c Case) spec.Folder {
	t.Helper()
	f, err := c.Template.Fetch(c.Name, c.Version)
	if err != nil {
		t.Fatalf("Fetch(%s, %s): %v", c.Name, c.Version, err)
	}
	return f
}

// edit writes body to the file at slash path p in f.
func edit(t *testing.T, f spec.Folder, p, body string) {
	t.Helper()
	dst := filepath.Join(f.Path, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := write.File(dst, []byte(body), write.Mode(0o600)); err != nil {
		t.Fatal(err)
	}
}

// wrong is a digest that is not d.
func wrong(d string) string {
	if d == "" || d[0] != '0' {
		return "0" + d[min(1, len(d)):]
	}
	return "1" + d[1:]
}
