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

// A folder with no drive is the shell's own on Windows alone.
//
// What it costs when this fails: a push from Git Bash's /tmp is judged in a
// folder that is not there, or every push named by its whole folder is
// refused on Linux and macOS.
func TestOnlyGitBashKnowsAFolderWithNoDrive(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		dir  string
		sep  rune
		want bool
	}{
		{"/tmp/repo", '\\', true},
		{"/", '\\', true},
		{"/c/repo", '\\', false},
		{"C:/repo", '\\', false},
		{"../repo", '\\', false},
		{"", '\\', false},
		{"/tmp/repo", '/', false},
	} {
		if got := shellsOwn(systemDir(c.dir, c.sep), c.sep); got != c.want {
			t.Errorf("%q where the separator is %q: %v, want %v", c.dir, c.sep, got, c.want)
		}
	}
}
