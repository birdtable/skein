package doctor

import (
	"errors"
	"io/fs"
	"slices"
	"testing"
)

// modes is each folder's answer; one it does not hold is not there.
type modes map[string]any

func (m modes) SharedWrite(dir string) (byMode bool, byList []string, err error) {
	switch v := m[dir].(type) {
	case bool:
		return v, nil, nil
	case []string:
		return false, v, nil
	case error:
		return false, nil, v
	}
	return false, nil, fs.ErrNotExist
}

// doctor names each worktree, clone and state folder its group or others can
// write, once, with one command that mends them all. A folder of the account's
// alone, or not there yet, is not named, and one whose mode does not read is
// unread, never safe.
//
// What it costs when this fails: a folder made under umask 0002 stays open to
// every account of the group, and nobody is told.
func TestDoctorNamesAFolderOthersCanWrite(t *testing.T) {
	t.Parallel()
	disk := modes{"/w/hub": true, "/w/builder 2": true, "/w/own": false, "/c/web": errors.New("permission denied")}
	warn, unread := SharedFolders(disk, []Named{{"hub's worktree", "/w/hub"}, {"builder-2's worktree", "/w/builder 2"}, {"own's worktree", "/w/own"},
		{"new's worktree", "/w/new"}, {"a main clone", "/c/web"}, {"a main clone", "/w/hub"}, {"skein's state folder", ""}})
	if want := []string{"writable by their group or by others: hub's worktree /w/hub, builder-2's worktree /w/builder 2; to mend it, run chmod -R go-w /w/hub '/w/builder 2'"}; !slices.Equal(warn, want) {
		t.Errorf("warned %q\nwant   %q", warn, want)
	}
	if want := []string{"who can write a main clone: permission denied"}; !slices.Equal(unread, want) {
		t.Errorf("unread %q, want %q", unread, want)
	}
	if warn, unread := SharedFolders(disk, []Named{{"own's worktree", "/w/own"}}); len(warn)+len(unread) != 0 {
		t.Errorf("a folder of its account's alone: %q, %q", warn, unread)
	}
}

// A folder an access list lets another account write is named with who, and
// with no chmod, which leaves a list as it is.
//
// What it costs when this fails: doctor gives a command that ends well and
// leaves the folder open, or says nothing of it.
func TestDoctorNamesAFolderAListLetsOthersWrite(t *testing.T) {
	t.Parallel()
	disk := modes{"/w/hub": []string{"/w/hub can be written by staff"}, "/w/own": false}
	warn, unread := SharedFolders(disk, []Named{{"hub's worktree", "/w/hub"}, {"own's worktree", "/w/own"}})
	if want := []string{"hub's worktree: /w/hub can be written by staff, by its access list, which chmod does not change"}; !slices.Equal(warn, want) || len(unread) != 0 {
		t.Errorf("warned %q, unread %q\nwant   %q", warn, unread, want)
	}
}
