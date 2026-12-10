package read

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// acme is the made-up project every config test reads.
const acme = "../../../tooling/fixtures/acme"

// docsShown is each Doc as level:file, the file relative to the project's folder.
func docsShown(t *testing.T, dir string, docs []spec.Doc) []string {
	t.Helper()
	out := make([]string, len(docs))
	for i, d := range docs {
		rel, err := filepath.Rel(dir, d.Path)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = d.Level + ":" + filepath.ToSlash(rel)
	}
	return out
}

// rel is each path relative to dir.
func rel(t *testing.T, dir string, paths []string) []string {
	t.Helper()
	out := make([]string, len(paths))
	for i, p := range paths {
		r, err := filepath.Rel(dir, p)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = filepath.ToSlash(r)
	}
	return out
}

// copyProject is acme's roster files copied into a folder of the test's
// own, each kind's file made older than the one after it by name is not:
// the newest first, so an order by time is not the order by name.
func copyProject(t *testing.T) string {
	t.Helper()
	dir := isolate.TempDir(t)
	if err := os.CopyFS(dir, os.DirFS(acme)); err != nil {
		t.Fatal(err)
	}
	kinds, err := os.ReadDir(filepath.Join(dir, KindsDir))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	for i, k := range kinds {
		when := at.Add(-time.Duration(i) * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, KindsDir, k.Name()), when, when); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// What it costs when this fails: config merges a kind's settings over
// another's, or the plan's roster is read from the old file, so team and
// remove show what is there and not what they would write.
func TestProject(t *testing.T) {
	t.Parallel()
	dir := copyProject(t)
	roster := filepath.Join(dir, "skein.toml")
	got, finds, err := ProjectFiles(Paths{Roster: roster})
	if err != nil || len(finds) > 0 {
		t.Fatalf("read acme: %v, %v", err, finds)
	}
	want := []string{
		"project:skein.toml",
		"kind:kinds/builder.toml", "kind:kinds/lead.toml", "kind:kinds/orchestrator.toml", "kind:kinds/reviewer.toml",
		"agent:agents/web-builder.toml",
	}
	if s := docsShown(t, dir, got.Docs); !slices.Equal(s, want) {
		t.Errorf("docs %v, want %v", s, want)
	}
	wantMD := []string{"skein.md", "kinds/builder.md", "kinds/lead.md", "kinds/orchestrator.md", "agents/web-builder.md"}
	if s := rel(t, dir, got.MD); !slices.Equal(s, wantMD) {
		t.Errorf("md %v, want %v", s, wantMD)
	}
	if p := projectOf(got.Docs[0]); p != "acme" {
		t.Errorf("project is %q from the file, want acme", p)
	}

	src := []byte("project = \"planned\"\n")
	got, _, err = ProjectFiles(Paths{Roster: roster, Source: src})
	if err != nil {
		t.Fatal(err)
	}
	if d := got.Docs[0]; d.Path != roster || projectOf(d) != "planned" {
		t.Errorf("with a Source the roster read %s, project %q: want the bytes given", d.Path, projectOf(d))
	}
	if len(got.Docs) != len(want) {
		t.Errorf("with a Source, %d docs, want the kinds and agents still read: %d", len(got.Docs), len(want))
	}
}

// What it costs when this fails: a kind named against the rule starts an
// agent config cannot name, or stops the whole roster from reading.
func TestProjectNames(t *testing.T) {
	t.Parallel()
	dir := copyProject(t)
	for _, name := range []string{"Builder2.toml", "Builder2.md", "2nd.toml", "has_under.toml"} {
		writeFile(t, filepath.Join(dir, KindsDir), name, "summary = \"x\"\n")
	}
	got, finds, err := ProjectFiles(Paths{Roster: filepath.Join(dir, "skein.toml")})
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, f := range finds {
		if f.Level != Kind || !strings.Contains(f.Text, "is not a kind's name") {
			t.Errorf("finding %v: want a kind's name refused", f)
		}
		named = append(named, f.At.File)
	}
	want := []string{"kinds/2nd.toml", "kinds/Builder2.toml", "kinds/Builder2.md", "kinds/has_under.toml"}
	if !slices.Equal(named, want) {
		t.Errorf("findings name %v, want %v", named, want)
	}
	for _, d := range got.Docs {
		if strings.Contains(d.Path, "Builder2") || strings.Contains(d.Path, "2nd") || strings.Contains(d.Path, "has_under") {
			t.Errorf("%s was read", d.Path)
		}
	}
	if len(got.Docs) != 6 {
		t.Errorf("%d docs, want acme's 6 still read", len(got.Docs))
	}
}

// projectOf is the project key d holds.
func projectOf(d spec.Doc) string {
	v, _ := d.Lookup("project")
	return v.Str
}
