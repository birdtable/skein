package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/go-files/trust"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The walk's disk reads a folder's entries and a link's text as
// written, relative or not, and never follows it.
//
// What it costs when this fails: doctor reads a relative link into the hooks
// as its resolved path, or as nothing, and the copy it should name goes unsaid.
func TestDiskReadsEntriesAndALinksTextAsWritten(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "hooks"), filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	es, err := Disk{}.ReadDir(dir)
	if err != nil || len(es) != 2 || es[0].Name() != "a" || es[1].Name() != "b" {
		t.Fatalf("entries: %v, %v", es, err)
	}
	if got, err := (Disk{}).Readlink(filepath.Join(dir, "a")); err != nil || got != filepath.Join("..", "hooks") {
		t.Errorf("link: %q, %v", got, err)
	}
}

// A folder at 775 or 777 is one others can write, whatever the umask it was
// made under, and one at 755 is not; on Windows, which keeps no such bits, none
// is. One that is not there says so.
//
// What it costs when this fails: doctor passes a worktree every account of the
// group can write, or names every folder of a Windows PC.
func TestSharedWriteReadsTheGroupsAndOthersWrite(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, bits, err := trust.GroupOf(f) // a system that gives a file no owning group keeps no group's bit
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[os.FileMode]bool{os.FileMode(0o755): false, os.FileMode(0o700): false, os.FileMode(0o775): true, os.FileMode(0o757): true} {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		if got, lists, err := (Disk{}).SharedWrite(dir); err != nil || len(lists) != 0 || got != (want && bits) {
			t.Errorf("%o: %v, %q, %v", mode, got, lists, err)
		}
	}
	if _, _, err := (Disk{}).SharedWrite(filepath.Join(dir, "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a folder that is not there: %v", err)
	}
}

// go-files' OthersWrite with an error and no finding has not read who can
// write: the answer is that error, never a plain no.
//
// What it costs when this fails: doctor passes a folder whose list it could not
// read as one only its account can write.
func TestAnUnreadListIsNeverNobody(t *testing.T) {
	t.Parallel()
	unread := errors.New("a list that cannot be read")
	byMode := &trust.Unsafe{Observed: "its group can write", Fix: trust.Fix{Clear: 1}} // any bit at all
	byList := &trust.Unsafe{Observed: "a list lets staff write", Fix: trust.Fix{Revoke: "gid:20"}}
	for _, c := range []struct {
		name  string
		found []*trust.Unsafe
		err   error
		mode  bool
		lists []string
		want  error
	}{
		{"an error and no finding", nil, unread, false, nil, unread},
		{"no finding and no error", nil, nil, false, nil, nil},
		{"the mode's", []*trust.Unsafe{byMode}, nil, true, nil, nil},
		{"the mode's, the list unread", []*trust.Unsafe{byMode}, unread, true, nil, nil},
		{"a list's", []*trust.Unsafe{byList}, nil, false, []string{"a list lets staff write"}, nil},
		{"both", []*trust.Unsafe{byMode, byList}, nil, true, []string{"a list lets staff write"}, nil},
	} {
		if mode, lists, err := shared(c.found, c.err); mode != c.mode || !slices.Equal(lists, c.lists) || !errors.Is(err, c.want) {
			t.Errorf("%s: %v, %q, %v", c.name, mode, lists, err)
		}
	}
}
