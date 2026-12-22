package hooks

import "testing"

// A folder as Git Bash writes it is read as Windows names it, and nowhere
// else is a folder's name changed.
//
// What it costs when this fails: on Windows a push named by its whole folder,
// git -C /c/fleet push, is judged in a folder that is not there, so a roster
// that does not load lands on the default branch.
func TestAGitBashFolderIsReadAsTheSystemNamesIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		dir  string
		sep  rune
		want string
	}{
		{"/c/fleet", '\\', "C:/fleet"},
		{"/D/fleet/x", '\\', "D:/fleet/x"},
		{"/c", '\\', "C:/"},
		{"/fleet", '\\', "/fleet"},
		{"/1/fleet", '\\', "/1/fleet"},
		{"../fleet", '\\', "../fleet"},
		{"C:/fleet", '\\', "C:/fleet"},
		{"", '\\', ""},
		{"/c/fleet", '/', "/c/fleet"},
	} {
		if got := systemDir(c.dir, c.sep); got != c.want {
			t.Errorf("%q where the separator is %q: %q, want %q", c.dir, c.sep, got, c.want)
		}
	}
}
