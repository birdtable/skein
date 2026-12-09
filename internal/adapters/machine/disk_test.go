package machine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
