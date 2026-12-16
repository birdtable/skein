package standdown

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/gitread"
)

func n(v int) *int { return &v }

// What is unsaved, said in words, and a tree that could not be read
// is never clean.
func TestUnsavedSaysWhatIsUnsaved(t *testing.T) {
	for _, c := range []struct {
		st   gitread.State
		err  error
		want string
	}{
		{gitread.State{Branch: "skein/b", Dirty: n(0), Unpushed: n(0)}, nil, ""},
		{gitread.State{Branch: "skein/b", Dirty: n(2), Unpushed: n(0)}, nil, "2 changed paths not committed"},
		{gitread.State{Branch: "skein/b", Dirty: n(0), Unpushed: n(1)}, nil, "1 commit on skein/b not pushed"},
		{gitread.State{Branch: "skein/b", Dirty: n(1), Unpushed: n(3)}, nil, "1 changed path and 3 commits not pushed on skein/b"},
		{gitread.State{Branch: "skein/b", Dirty: n(0), Why: "the branch has no upstream"}, nil, "no upstream"},
		{gitread.State{Branch: "skein/b", Dirty: n(0)}, nil, "could not be read"},
		{gitread.State{}, nil, "changes could not be read"},
		{gitread.State{}, errors.New("not a git repository"), "not a git repository"},
	} {
		got := Unsaved(c.st, c.err)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%+v %v: %q, want %q", c.st, c.err, got, c.want)
		}
	}
}
