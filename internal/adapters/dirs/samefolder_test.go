package dirs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The file system says whether a folder in another letter case is the same
// one: the answer wanted is read from whether the other spelling is there once
// one is made, so the test holds on a system of either kind. Two folders made
// apart are two, one not there is another than one that is, and two that are
// not there are unread. The short name Windows may keep beside a long one is
// asked the same way: where the system finds it, it is the folder.
//
// What it costs when this fails: a stranger's session is taken for an agent's
// where case is kept, or an agent's own for nobody's where it is not.
func TestSameFolderIsTheFileSystemsAnswer(t *testing.T) {
	t.Parallel()
	in := isolate.TempDir(t)
	dir, other := filepath.Join(in, "builder"), filepath.Join(in, "BUILDER")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	ignoresCase := spec.No
	if _, err := os.Stat(other); err == nil {
		ignoresCase = spec.Yes
	}
	if err := os.MkdirAll(filepath.Join(in, "hub"), 0o700); err != nil {
		t.Fatal(err)
	}
	long, short := filepath.Join(in, "builder-of-things"), filepath.Join(in, "BUILDE~1")
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	hasShort := spec.No
	if _, err := os.Stat(short); err == nil {
		hasShort = spec.Yes
	}
	t.Logf("ignores case %v, keeps short names %v", ignoresCase == spec.Yes, hasShort == spec.Yes)
	for _, c := range []struct {
		name, a, b string
		want       spec.Tri
	}{
		{"itself", dir, dir, spec.Yes},
		{"another case", dir, other, ignoresCase},
		{"another case, the other way", other, dir, ignoresCase},
		{"its short name", long, short, hasShort},
		{"another folder", dir, filepath.Join(in, "hub"), spec.No},
		{"one not there", dir, filepath.Join(in, "gone"), spec.No},
		{"neither there", filepath.Join(in, "gone"), filepath.Join(in, "GONE"), spec.Unread},
	} {
		if got := SameFolder(c.a, c.b); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
