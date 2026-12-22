package dir

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/gate"
)

// TestEachCommandSaysTheDirectoryItRunsIn: the gate holds a push against the repo it pushes
// from, so git -C and the cd before it are read, and where the reading can't see whether a cd
// took effect, every directory the push may run in is said.
func TestEachCommandSaysTheDirectoryItRunsIn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, line string
		// the git command's directory, the others it may run in, and why it is unknown
		dir     string
		maybe   []string
		unknown string
	}{
		{name: "git -C names the directory", line: "git -C ../other push", dir: "../other"},
		{name: "a cd before it", line: "cd sub && git push", dir: "sub", maybe: []string{""}},
		{name: "a bare push runs in the cwd", line: "git push origin HEAD", dir: ""},
		// git joins its -C's, each relative to the one before it
		{name: "two -C's join", line: "git -C a -C b push", dir: "a/b"},
		{name: "a whole -C replaces the one before", line: "git -C a -C /srv/b push", dir: "/srv/b"},
		// Windows: a path whole by its drive replaces the one before, and git.exe is git
		{name: "a -C with a drive after a cd", line: "cd sub && git -C C:/b push", dir: "C:/b", maybe: nil},
		{name: "a cd to a drive after a cd", line: `cd sub && cd 'D:\b' && git push`, dir: "D:/b", maybe: []string{"", "sub"}},
		// a path on a drive is read by its parts, whichever way they are written, and keeps its drive
		{name: "cd .. from a drive's folder", line: `cd 'C:\a\b' && cd .. && git push`, dir: "C:/a", maybe: []string{"", "..", "C:/a/b"}},
		{name: "a drive's root has no parent", line: "git -C C:/../b push", dir: "C:/b"},
		{name: "a climb above a drive", line: "git -C C:/a -C ../../d/b push", dir: "/../d/b"},
		{name: "a step on from above a drive", line: "git -C C:/a -C ../../d -C b push", dir: "/../d/b"},
		{name: "a whole path after a climb", line: "git -C C:/a -C ../../d -C C:/b push", dir: "C:/b"},
		{name: "a -C above Git Bash's drive", line: "git -C /c/a -C ../../d/b push", dir: "/../d/b"},
		{name: "a -C within Git Bash's drive", line: "git -C /c/a -C ../b push", dir: "/c/b"},
		{name: "a longer name with a colon is no drive", line: "git -C a -C bc:/d push", dir: "a/bc:/d"},
		{name: "git.exe", line: "git.exe -C ../other push", dir: "../other"},
		{name: "git in capitals", line: "GIT -C ../other push", dir: "../other"},
		{name: "-C after a cd is relative to it", line: "cd sub && git -C ../other push", dir: "other", maybe: []string{"../other"}},
		// two cd's: every one taken is Dir, and any of them not taken is a Maybe, the second alone too
		{name: "two cd's in turn", line: "cd x && cd y && git push", dir: "x/y", maybe: []string{"", "x", "y"}},
		{name: "a cd after ;", line: "cd sub; git push", dir: "sub", maybe: []string{""}},
		// the reading is flat: a cd in a subshell is read as if it held, and the cwd is a Maybe
		{name: "a cd in a subshell", line: "(cd sub) && git push", dir: "sub", maybe: []string{""}},
		{name: "a cd and push in a subshell", line: "(cd sub && git push)", dir: "sub", maybe: []string{""}},
		{name: "a cd in sh -c", line: `sh -c 'cd sub && git push'`, dir: "sub", maybe: []string{""}},
		{name: "cd .. back to the cwd", line: "cd sub && cd .. && git push", dir: "", maybe: []string{"..", "sub"}},
		{name: "cd's options passed over", line: "cd -P -- sub && git push", dir: "sub", maybe: []string{""}},
		{name: "git's -c value is no directory", line: "git -c core.x=1 -C a push", dir: "a"},
		{name: "a wrapper", line: "FOO=1 env git -C ../shop push", dir: "../shop"},
		// what can't be read is said, never taken as the cwd
		{name: "-C to a variable", line: `git -C "$REPO" push`, unknown: "git -C $REPO is a word the shell expands"},
		{name: "cd to a variable", line: "cd $D && git push", unknown: "cd $D is a word the shell expands"},
		{name: "cd home", line: "cd && git push", unknown: "cd with no directory goes to the home folder"},
		{name: "cd -", line: "cd - && git push", unknown: "cd - goes back to a directory the line does not name"},
		{name: "cd to ~", line: "cd ~/x && git push", unknown: "cd ~/x is a word the shell expands"},
		{name: "popd", line: "pushd a && popd && git push", unknown: "popd goes back to a directory the line does not name"},
		{name: "--git-dir", line: "git --git-dir=../o/.git push", unknown: "git --git-dir names a repo apart from the directory"},
		{name: "--work-tree", line: "git --work-tree ../o push", unknown: "git --work-tree names a repo apart from the directory"},
		{name: "too many cd's", line: strings.Repeat("cd a && ", MaxCd+1) + "git push", unknown: "more than 6 cd's come before it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmds, err := Of(tc.line)
			if err != nil {
				t.Fatalf("%q: %v", tc.line, err)
			}
			i := slices.IndexFunc(cmds, func(c Command) bool { return len(c.Words) > 0 && c.Words[0] == "git" })
			if i < 0 {
				t.Fatalf("%q: no git command in %v", tc.line, cmds)
			}
			c := cmds[i]
			if c.Dir != tc.dir || !slices.Equal(c.Maybe, tc.maybe) || c.Unknown != tc.unknown {
				t.Errorf("%q: dir %q maybe %q unknown %q, want dir %q maybe %q unknown %q",
					tc.line, c.Dir, c.Maybe, c.Unknown, tc.dir, tc.maybe, tc.unknown)
			}
		})
	}
}

// A command before a cd runs where the line started, and the words keep git's globals, so a
// caller still sees the -C it was given.
func TestACommandBeforeACdRunsInTheCwd(t *testing.T) {
	t.Parallel()
	cmds, err := Of("git status && cd sub && git -C x push")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 3 || cmds[0].Dir != "" || cmds[0].Maybe != nil || cmds[1].Dir != "" || cmds[2].Dir != "sub/x" {
		t.Errorf("got %+v", cmds)
	}
	if want := []string{"git", "-C", "x", "push"}; !slices.Equal(cmds[2].Words, want) {
		t.Errorf("words %q, want %q", cmds[2].Words, want)
	}
}

// A line the gate can't read is the gate's ErrUnparsed, which it holds.
func TestALineTheGateCantReadIsUnparsed(t *testing.T) {
	t.Parallel()
	if cmds, err := Of("cd sub && git push 'unclosed"); !errors.Is(err, gate.ErrUnparsed) || cmds != nil {
		t.Errorf("got %v, %v; want no command and gate.ErrUnparsed", cmds, err)
	}
}
