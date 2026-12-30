package dirs

import (
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/birdtable/go-files/trust/trusttest"
)

// otherGroup is a group of this machine the test's account is not in.
func otherGroup(t *testing.T) string {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	mine, err := me.GroupIds()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"daemon", "nogroup", "bin", "sys", "wheel", "nobody"} {
		g, err := user.LookupGroup(name)
		if err == nil && !slices.Contains(mine, g.Gid) {
			return name
		}
	}
	t.Fatal("this account is in every group tried, so no refusal can be shown")
	return ""
}

// A folder is made for a group this account is in, with the mode asked, and
// refused for one it is not in or that no machine has, with nothing made.
//
// What it costs when this fails: the approvals socket's folder is left for a
// group its owner did not name.
func TestMkdirGroupMakesForItsOwnGroupsAlone(t *testing.T) {
	t.Parallel()
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	own, err := user.LookupGroupId(me.Gid)
	if _, notANumber := strconv.Atoi(me.Gid); err != nil && notANumber == nil {
		t.Fatal(err) // a numbered group has a name to find
	}
	if err != nil {
		t.Skip("needs the name of this account's own group, and this system gives none: " + err.Error()) //nolint:forbidigo // tests.admission.5: a system whose groups have no numbers may give the account itself as its primary group, so there is no own group to make a folder for
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "made")
	for range 2 { // the second takes the folder as the first made it
		if err := MkdirGroup(dir, own.Name, os.FileMode(0o750)); err != nil {
			t.Fatal(err)
		}
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("the folder is %v, %v; want a folder", fi, err)
	}
	trusttest.Perm(t, dir, 0o750)

	for name, c := range map[string]struct {
		group string
		want  error
	}{
		"another's": {otherGroup(t), fs.ErrPermission},
		"no such":   {"no-such-group-3454", fs.ErrNotExist},
	} {
		refused := filepath.Join(parent, "refused")
		if err := MkdirGroup(refused, c.group, os.FileMode(0o750)); !errors.Is(err, c.want) {
			t.Errorf("%s group %q: %v, want %v", name, c.group, err, c.want)
		}
		if _, err := os.Lstat(refused); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s group: a refused call left the folder: %v", name, err)
		}
	}

	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := MkdirGroup(dir, own.Name, os.FileMode(0o750)); err == nil {
		t.Error("a folder already there with another mode was taken")
	}
	if err := MkdirGroup("made", own.Name, os.FileMode(0o750)); err == nil {
		t.Error("a relative folder was taken")
	}
}
