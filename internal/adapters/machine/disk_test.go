package machine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The disk guard's reading is the volume's free space at the nearest folder
// that is there, and a folder it cannot reach is unread, never free (R5,
// the state folder.
func TestDiskReadsTheNearestFolderThatIsThere(t *testing.T) {
	dir := t.TempDir()
	r := Disk(filepath.Join(dir, "not", "made", "yet"))
	if r.Free == nil || *r.Free <= 0 || r.Unread != "" || r.Path != dir {
		t.Fatalf("a folder not made yet: %+v", r)
	}
	if r := Disk(""); r.Free != nil || r.Unread == "" {
		t.Errorf("no folder: %+v", r)
	}
	f := filepath.Join(dir, "file")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if r := Disk(filepath.Join(f, "under")); r.Free != nil || !strings.Contains(r.Unread, "not a directory") {
		t.Errorf("a folder under a file: %+v", r)
	}
}

// TestAFileIsNeverTheNearestFolderOfAPathUnderIt holds the walk up from a
// folder that is not made yet to folders: a file on the way is the error of
// a path through a file, on every system, and names no volume.
//
// What it costs when this fails: the disk guard asks the free space of a
// file, and what it reports rests on what each system happens to answer
// for one.
func TestAFileIsNeverTheNearestFolderOfAPathUnderIt(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	f := filepath.Join(dir, "file")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, under := range []string{filepath.Join(f, "under"), filepath.Join(f, "under", "deeper")} {
		at, err := existing(under)
		if at != "" || err == nil || !strings.Contains(err.Error(), under+": not a directory") {
			t.Errorf("existing(%s) = %q, %v, want no folder and a path through a file refused", under, at, err)
		}
	}
	if at, err := existing(filepath.Join(dir, "not", "made")); at != dir || err != nil {
		t.Errorf("a folder not made yet under %s: %q, %v, want %s", dir, at, err, dir)
	}
}

// Read takes the disk guard's reading at skein's state folder.
func TestReadTakesTheStateFoldersDisk(t *testing.T) {
	dir := t.TempDir()
	if d := Read(filepath.Join(dir, "skein")).Disk; d.Free == nil || d.Path != dir {
		t.Errorf("the state folder %s/skein, not made yet: %+v", dir, d)
	}
	if d := Read("").Disk; d.Free != nil || d.Unread == "" {
		t.Errorf("no state folder named: %+v", d)
	}
}
