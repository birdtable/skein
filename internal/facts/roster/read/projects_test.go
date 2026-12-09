package read

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// projects.toml is read as each [project.<name>], sorted by name whatever
// order the file writes them in, with its file, its registered time and
// the lines of its header and both keys. An offset time keeps its offset
// and a local date reads as UTC; a key the reader does not know is left
// alone. A file that is not there is Missing and no error; a [project] that
// is not a table of tables, and a file or registered of the wrong kind, are
// errors naming the file and the line.
//
// What it costs when this fails: skein's list of projects comes out in the
// file's order, so the project a command picks moves with an edit, or a
// registry with a bad line is read as no projects and every project looks
// unregistered.
func TestProjects(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path := filepath.Join(dir, "projects.toml")
	src := `# the projects on this machine
[project.zeta]
file = "/work/zeta/skein.toml"
registered = 2026-10-21T08:00:00Z

[project.acme]
registered = 2026-10-20
file = "/work/acme/skein.toml"
note = "kept by hand"

[project.mid]
file = "/work/mid/skein.toml"
`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := Projects(path)
	if err != nil {
		t.Fatal(err)
	}
	want := ProjectsDoc{Path: path, Projects: []ProjectTable{
		{Name: "acme", File: "/work/acme/skein.toml", Registered: time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC), At: 6, FileLine: 8, SinceLine: 7},
		{Name: "mid", File: "/work/mid/skein.toml", At: 11, FileLine: 12},
		{Name: "zeta", File: "/work/zeta/skein.toml", Registered: time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC), At: 2, FileLine: 3, SinceLine: 4},
	}}
	if !reflect.DeepEqual(doc, want) {
		t.Errorf("projects.toml read as\n%+v\nwant\n%+v", doc, want)
	}

	none, err := Projects(filepath.Join(dir, "nothing.toml"))
	if err != nil || !none.Missing || none.Projects != nil {
		t.Errorf("no file: %+v %v, want Missing and no error", none, err)
	}
	empty := filepath.Join(dir, "empty.toml")
	if err := os.WriteFile(empty, []byte("# nothing registered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if d, err := Projects(empty); err != nil || d.Missing || len(d.Projects) != 0 {
		t.Errorf("a file with no [project]: %+v %v", d, err)
	}

	for name, c := range map[string]struct{ src, says string }{
		"project not a table":   {"project = 3\n", "bad.toml:1: project is not a table of [project.<name>]: it holds an integer"},
		"a project not a table": {"[project]\nacme = \"x\"\n", "bad.toml:2: project.acme is not a table: it holds a string"},
		"file not a string":     {"[project.acme]\nfile = 3\n", "bad.toml:2: project.acme file is not a string: it holds an integer"},
		"registered a string":   {"[project.acme]\nregistered = \"yesterday\"\n", "bad.toml:2: project.acme registered: not a datetime: it holds a string"},
		"syntax":                {"[project.acme\n", "bad.toml:1"},
	} {
		bad := filepath.Join(dir, "bad.toml")
		if err := os.WriteFile(bad, []byte(c.src), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Projects(bad); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want an error saying %q", name, err, c.says)
		}
	}
}
