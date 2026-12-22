package dir

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/skein/internal/domain/gate"
)

// TestEachCommandSaysTheDirectoryItRunsIn: the gate holds a push against the repo it pushes
// from, so git -C and the cd before it are read, and where the reading can't see whether a cd
// took effect, every directory the push may run in is said.
func TestEachCommandSaysTheDirectoryItRunsIn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, line string
		// the git command's directory from /w, the others it may run in, and why it is unknown
		dir     string
		maybe   []string
		unknown string
	}{
		{name: "git -C names the directory", line: "git -C other push", dir: "/w/other"},
		{name: "a cd before it", line: "cd sub && git push", dir: "/w/sub", maybe: []string{"/w"}},
		{name: "a bare push runs in the cwd", line: "git push origin HEAD", dir: "/w"},
		// git joins its -C's, each relative to the one before it
		{name: "two -C's join", line: "git -C a -C b push", dir: "/w/a/b"},
		{name: "a whole -C replaces the one before", line: "git -C a -C /srv/b push", dir: "/srv/b"},
		{name: "a longer name with a colon is no drive", line: "git -C a -C bc:/d push", dir: "/w/a/bc:/d"},
		{name: "git.exe", line: "git.exe -C other push", dir: "/w/other"},
		{name: "git in capitals", line: "GIT -C other push", dir: "/w/other"},
		// git goes up from where a link leads, so its .. is the disk's to read; cd goes up the path
		// as written, and cd -P as git does, with every step on from there
		{name: "git -C goes up from a link", line: "git -C /srv/link/../b push", dir: "/srv/link/../b"},
		{name: "-C after a cd is relative to it", line: "cd sub && git -C ../other push", dir: "/w/sub/../other", maybe: []string{"/w/../other"}},
		{name: "cd goes up the path", line: "cd /srv/link/../b && git push", dir: "/srv/b", maybe: []string{"/w"}},
		{name: "cd -P goes up from a link", line: "cd -P /srv/link && cd ../b && git push", dir: "/srv/link/../b", maybe: []string{"/w", "/srv/link", "/b"}},
		{name: "a whole cd after cd -P", line: "cd -P link; cd /srv/x/../b; git push", dir: "/srv/b", maybe: []string{"/w", "/w/link"}},
		// two cd's: every one taken is Dir, and any of them not taken is a Maybe, the second alone too
		{name: "two cd's in turn", line: "cd x && cd y && git push", dir: "/w/x/y", maybe: []string{"/w", "/w/x", "/w/y"}},
		{name: "a cd after ;", line: "cd sub; git push", dir: "/w/sub", maybe: []string{"/w"}},
		// the reading is flat: a cd in a subshell is read as if it held, and the cwd is a Maybe
		{name: "a cd in a subshell", line: "(cd sub) && git push", dir: "/w/sub", maybe: []string{"/w"}},
		{name: "a cd and push in a subshell", line: "(cd sub && git push)", dir: "/w/sub", maybe: []string{"/w"}},
		{name: "a cd in sh -c", line: `sh -c 'cd sub && git push'`, dir: "/w/sub", maybe: []string{"/w"}},
		{name: "cd .. back to the cwd", line: "cd sub && cd .. && git push", dir: "/w", maybe: []string{"/w/sub", "/"}},
		{name: "cd's options passed over", line: "cd -P -- sub && git push", dir: "/w/sub", maybe: []string{"/w"}},
		{name: "git's -c value is no directory", line: "git -c core.x=1 -C a push", dir: "/w/a"},
		{name: "a wrapper", line: "FOO=1 env git -C shop push", dir: "/w/shop"},
		// a system with no drives has folders of these names as any
		{name: "a folder at the root", line: "git -C /tmp/x push", dir: "/tmp/x"},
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
			c := pushOf(t, shell.SystemUnix, "/w", tc.line)
			if tc.unknown != "" {
				tc.dir = c.Dir // a folder that can't be read has none to judge
			}
			var maybe []string
			for _, p := range c.Maybe {
				maybe = append(maybe, p.Dir)
			}
			if c.Dir != tc.dir || c.Unplaced != "" || !slices.Equal(maybe, tc.maybe) || c.Unknown != tc.unknown {
				t.Errorf("%q: %+v maybe %q unknown %q, want dir %q maybe %q unknown %q",
					tc.line, c.Place, maybe, c.Unknown, tc.dir, tc.maybe, tc.unknown)
			}
		})
	}
}

// pushOf is the line's git command, given in cwd on sys.
func pushOf(t *testing.T, sys shell.System, cwd, line string) Command {
	t.Helper()
	cmds, err := Of(sys, cwd, line)
	if err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	i := slices.IndexFunc(cmds, func(c Command) bool { return c.Words[0] == "git" })
	if i < 0 {
		t.Fatalf("%q: no git command in %v", line, cmds)
	}
	return cmds[i]
}

// On Windows a folder is the system's by its drive or its share, however the line writes it, and
// one only Git Bash's mounts place is said, never read as a folder of the session's drive.
//
// What it costs when this fails: a push from Git Bash's /tmp, or from another drive, is judged by
// the repo of a folder on the session's drive.
func TestAFolderOnWindowsIsPlacedOrSaid(t *testing.T) {
	t.Parallel()
	const bash, none = ", a folder only Git Bash knows", ", which has no folder to start from"
	for _, tc := range []struct{ cwd, line, dir, unplaced string }{
		{`C:\work\me`, "git push", `C:\work\me`, ""},
		{`C:\work\me`, "git -C /c/fleet push", "C:/fleet", ""},
		{`C:\work\me`, "git -C /D/fleet push", "D:/fleet", ""},
		{`C:\work\me`, "cd /c && git push", "C:/", ""},
		{`C:\work\me`, `cd 'D:\b' && git push`, "D:/b", ""},
		{`C:\work\me`, "cd sub && git push", "C:/work/me/sub", ""},
		{`C:\work\me`, "cd ../other && git push", "C:/work/me/../other", ""},
		{`\\host\share\me`, "cd ../other && git push", "//host/share/me/../other", ""},
		// placed as written: that it is no folder is the disk's to say
		{`C:\work\me`, "git -C nul push", "C:/work/me/nul", ""},
		{`C:\work\me`, "git -C /tmp/x push", "", "/tmp/x" + bash},
		{`C:\work\me`, "cd / && git push", "", "/" + bash},
		{`C:\work\me`, "cd /tmp && cd x && git push", "", "/tmp/x" + bash},
		{`C:\work\me`, "cd /tmp && git -C C:/x push", "C:/x", ""},
		{`C:\work\me`, "cd ../../../tmp/x && git push", "", "../../../tmp/x" + bash},
		{`C:\work\me`, "git -C /c/a -C ../../d/b push", "", "../../d/b" + bash},
		{`C:\work\me`, "git -C C:/../b push", "", "C:/../b" + bash},
		{`C:\work\me`, "git -C C:x push", "", "C:x" + bash},
		// cd -P goes up from where a link leads, which the system's own .. does not
		{`C:\work\me`, "cd -P link && cd ../b && git push", "", "../b, a folder above where a link leads"},
		{"", "cd sub && git push", "", "sub" + none},
		{"", "git -C /c/x push", "C:/x", ""},
	} {
		if c := pushOf(t, shell.SystemWindows, tc.cwd, tc.line); c.Dir != tc.dir || c.Unplaced != tc.unplaced || c.Unknown != "" {
			t.Errorf("%q from %q: %+v unknown %q, want %q, %q", tc.line, tc.cwd, c.Place, c.Unknown, tc.dir, tc.unplaced)
		}
	}
	if c := pushOf(t, shell.SystemWindows, `C:\w`, "cd /tmp/x; cd C:/o; git push"); c.Dir != "C:/o" || !slices.Contains(c.Maybe, Place{Unplaced: "/tmp/x" + bash}) {
		t.Errorf("a cd to a place not known, had the next one failed: %+v", c)
	}
	if c := pushOf(t, shell.SystemUnix, "", "cd sub && git push"); c.Unplaced != "sub"+none {
		t.Errorf("a relative cd from no folder: %+v", c)
	}
}

// A command before a cd runs where the line started, and the words keep git's globals, so a
// caller still sees the -C it was given.
func TestACommandBeforeACdRunsInTheCwd(t *testing.T) {
	t.Parallel()
	cmds, err := Of(shell.SystemUnix, "/w", "git status && cd sub && git -C x push")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 3 || cmds[0].Dir != "/w" || cmds[0].Maybe != nil || cmds[1].Dir != "/w" || cmds[2].Dir != "/w/sub/x" {
		t.Errorf("got %+v", cmds)
	}
	if want := []string{"git", "-C", "x", "push"}; !slices.Equal(cmds[2].Words, want) {
		t.Errorf("words %q, want %q", cmds[2].Words, want)
	}
}

// A line the gate can't read is the gate's ErrUnparsed, which it holds.
func TestALineTheGateCantReadIsUnparsed(t *testing.T) {
	t.Parallel()
	if cmds, err := Of(shell.SystemUnix, "/w", "cd sub && git push 'unclosed"); !errors.Is(err, gate.ErrUnparsed) || cmds != nil {
		t.Errorf("got %v, %v; want no command and gate.ErrUnparsed", cmds, err)
	}
}
