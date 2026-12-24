package cmd

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sharedDisk finds no link anywhere, and holds each folder in open as one others can write.
type sharedDisk struct{ open []string }

func (sharedDisk) ReadDir(string) ([]fs.DirEntry, error) { return nil, nil }
func (sharedDisk) Readlink(string) (string, error)       { return "", fs.ErrInvalid }
func (d sharedDisk) SharedWrite(dir string) (byMode bool, byList []string, err error) {
	for _, o := range d.open {
		if filepath.Clean(dir) == filepath.Clean(o) {
			return true, nil, nil
		}
	}
	return false, nil, nil
}

// doctor asks of each agent's worktree, each main clone and skein's state
// folder whether others can write it, and names those they can with the
// command that mends them.
//
// What it costs when this fails: the folders skein made before its panes were
// narrowed stay open to the group, and doctor says nothing of them.
func TestDoctorNamesTheFoldersOthersCanWrite(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment and Disk is the build's wiring
	p := newProject(t, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n")
	d := envDirs(t)
	f := loadedRoster(d, p.file).Formation
	all := sharedFolders(d, f)
	if len(all) != 3 {
		t.Fatalf("the folders asked of: %+v, want a worktree, a clone and the state folder", all)
	}
	disk := sharedDisk{}
	for _, n := range all {
		disk.open = append(disk.open, n.Path)
	}
	swap(t, &Disk, doctorDisk(disk))
	said := strings.Join(ReadDoctor(t.Context(), time.Now, p.file).Warnings, "\n")
	for _, want := range []string{"writable by their group or by others: hub's worktree ", ", a main clone ", ", skein's state folder ", "; to mend it, run chmod -R go-w "} {
		if !strings.Contains(said, want) {
			t.Errorf("doctor's warnings lack %q:\n%s", want, said)
		}
	}
	swap(t, &Disk, doctorDisk(sharedDisk{}))
	if said := strings.Join(ReadDoctor(t.Context(), time.Now, p.file).Warnings, "\n"); strings.Contains(said, "writable by") {
		t.Errorf("with none open, doctor said:\n%s", said)
	}
}
