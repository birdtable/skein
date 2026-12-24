package starterfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A new fleet's file, written in a folder made for it, is read back from the
// disk by the reader every command uses as the roster it was made for: its
// project, its cap and its agents, each in its repo.
//
// What it costs when this fails: skein fleet init says it wrote a roster, and the
// next command can't read it or starts other agents than it named.
func TestANewFleetsFileReadsBackAsItsRoster(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		body   []byte
		limit  int
		agents []string
	}{
		{"one builder", formation.Starter("acme", "0.1", "me/acme"), 1, []string{"builder-1"}},
		{"a team of three", formation.TeamStarter("acme", "0.1", "me/acme", 3), 3, []string{"lead", "builder-1", "e2e"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(isolate.TempDir(t), "fleets", "acme")
			if err := MakeDir(dir); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, formation.FileName)
			if err := WriteNew(path, c.body); err != nil {
				t.Fatal(err)
			}
			f, err := rostertree.LoadRoster(paths.Dirs{Config: filepath.Join(dir, "config")}, path)
			if err != nil {
				t.Fatalf("the reader refuses the new file: %v", err)
			}
			var names []string
			for _, a := range f.Agents {
				names = append(names, a.Name)
				if a.Repo != "me/acme" {
					t.Errorf("%s works in %q, want me/acme", a.Name, a.Repo)
				}
			}
			slices.Sort(names)
			want := slices.Sorted(slices.Values(c.agents))
			if f.Project != "acme" || f.Cap != c.limit || !slices.Equal(names, want) {
				t.Errorf("read back project %q, cap %d, agents %q; want acme, %d, %q", f.Project, f.Cap, names, c.limit, want)
			}
		})
	}
}

// A file that is there is refused as there, and keeps every byte.
//
// What it costs when this fails: a second skein fleet init writes a starter over
// the roster a person wrote.
func TestAFileThatIsThereIsNeverWrittenOver(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), formation.FileName)
	mine := []byte("project = \"mine\"\n")
	if err := WriteNew(path, mine); err != nil {
		t.Fatal(err)
	}
	if err := WriteNew(path, formation.Starter("acme", "0.1", "me/acme")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second write: %v, want that the file exists", err)
	}
	if got, err := os.ReadFile(path); err != nil || !slices.Equal(got, mine) {
		t.Errorf("the file holds %q (%v), want %q", got, err, mine)
	}
}

// Whether a file is there is yes, no, or an error where it can't be told, and
// a file is no folder.
//
// What it costs when this fails: a folder skein could not read counts as one
// with no roster, and init plans a new fleet in it.
func TestWhatIsThereIsToldFromWhatCantBeRead(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, formation.FileName)
	if there, err := Exists(file); there || err != nil {
		t.Errorf("before it is written: there %v, %v", there, err)
	}
	if err := WriteNew(file, nil); err != nil {
		t.Fatal(err)
	}
	if there, err := Exists(file); !there || err != nil {
		t.Errorf("once it is written: there %v, %v", there, err)
	}
	if there, err := Exists("no\x00path"); there || err == nil {
		t.Errorf("a path no system can read: there %v, %v, want an error", there, err)
	}
	if is, err := IsDir(dir); !is || err != nil {
		t.Errorf("the folder: a folder %v, %v", is, err)
	}
	if is, err := IsDir(file); is || err != nil {
		t.Errorf("the file: a folder %v, %v", is, err)
	}
}

// The folder a new fleet goes in, where none is named, is the one the
// command runs in.
//
// What it costs when this fails: skein fleet init writes its files in a folder the
// person is not in.
func TestTheFolderIsTheOneTheCommandRunsIn(t *testing.T) { //nolint:paralleltest // moves the process to another folder
	dir := isolate.TempDir(t)
	t.Chdir(dir)
	got, err := Cwd()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(got); err != nil || !os.SameFile(fi, want) {
		t.Errorf("the folder is %q (%v), want %q", got, err, dir)
	}
}
