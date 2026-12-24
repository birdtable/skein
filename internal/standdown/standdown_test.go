package standdown

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/gitread"
)

// What is unsaved, said in words, and a tree that could not be read
// is never clean.
func TestUnsavedSaysWhatIsUnsaved(t *testing.T) {
	for _, c := range []struct {
		st   gitread.State
		err  error
		want string
	}{
		{gitread.State{Branch: "skein/b", Dirty: new(0), Unpushed: new(0)}, nil, ""},
		{gitread.State{Branch: "skein/b", Dirty: new(2), Unpushed: new(0)}, nil, "2 files are changed"},
		{gitread.State{Branch: "skein/b", Dirty: new(0), Unpushed: new(1)}, nil, "1 commit isn't pushed"},
		{gitread.State{Branch: "skein/b", Dirty: new(1), Unpushed: new(3)}, nil, "3 commits aren't pushed, and 1 file is changed"},
		{gitread.State{Branch: "skein/b", Dirty: new(0), Why: "the branch has no upstream"}, nil, "no upstream"},
		{gitread.State{Branch: "skein/b", Dirty: new(0)}, nil, "could not be read"},
		{gitread.State{}, nil, "changes could not be read"},
		{gitread.State{}, errors.New("not a git repository"), "not a git repository"},
	} {
		got := Unsaved(c.st, c.err)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%+v %v: %q, want %q", c.st, c.err, got, c.want)
		}
	}
}
