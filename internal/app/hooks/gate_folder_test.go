package hooks

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A held push is judged in the folder it runs in, which cd and git -C
// name, not the session's: the repo, what the push carries and its default
// branch are read there. A folder that can't be read refuses (R9). The
// session is in /c/work/shop, whose repo the paused phase holds; /c/work/hq is
// the one repo it lets through.
//
// What it costs when this fails: a push of a held repo lands from a session
// that sits in an allowed one, and a push the phase lets through is refused.
func TestAHeldPushIsJudgedInTheFolderItRunsIn(t *testing.T) {
	t.Parallel()
	repos := map[string]string{"shop": "acme/shop", "hq": "acme/hq", "shop-wt": "acme/shop"}
	for _, c := range []struct {
		name, cwd, line string
		denied          bool
	}{
		{"git -C an allowed repo", "/c/work/shop", "git -C /c/work/hq push", false},
		{"git -C a held repo", "/c/work/hq", "git -C /c/work/shop push", true},
		{"git -C relative", "/c/work/shop", "git -C ../hq push", false},
		{"cd to an allowed repo", "/c/work/shop", "cd /c/work/hq && git push", false},
		{"cd to an allowed repo, piped", "/c/work/shop", "cd ../hq && git push 2>&1 | tail -3", false},
		{"cd to a held repo", "/c/work/hq", "cd /c/work/shop && git push", true},
		{"a push in a worktree", "/c/work/hq", "git -C /c/work/shop-wt push -u origin HEAD", true},
		{"a second push of the line", "/c/work/hq", "git push && git -C /c/work/shop push", true},
		{"a cd that may not have taken effect", "/c/work/shop", "cd /c/work/hq; git push", true},
		{"a cd in a subshell", "/c/work/shop", "(cd /c/work/hq) && git push", true},
		{"a cd in another shell", "/c/work/shop", `bash -c "cd /c/work/hq" && git push`, true},
		{"a push after a cd's chain failed", "/c/work/shop", "cd /c/work/hq && git push || git push", true},
		{"a folder the shell expands", "/c/work/hq", "cd $OTHER && git push", true},
		{"a folder that is no repo", "/c/work/hq", "git -C /c/work/gone push", true},
		{"a deploy after an allowed push", "/c/work/shop", "git -C /c/work/hq push && make deploy prod", true},
		{"a deploy in a held repo", "/c/work/hq", "cd /c/work/shop && make deploy prod", true},
		{"a deploy in an allowed repo", "/c/work/shop", "cd /c/work/hq && make deploy prod", false},
		{"a line no shell reads", "/c/work/hq", "cd /c/work/shop && git push 'unclosed", true},
		{"a folder with no drive", "/c/work/hq", "git -C /tmp/gone push", true},
		{"git by its path", "/c/work/hq", "/usr/bin/git -C /c/work/shop push", true},
		{"cd back to the session's folder", "/c/work/hq", "cd /c/work/hq && git push", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newGuardWorld(t, "builder-2", pausedFile)
			w.d.Remote = func(_ context.Context, dir string) (string, error) {
				if r, ok := repos[path.Base(slashed(dir))]; ok {
					return r, nil
				}
				return "", errors.New("no such folder")
			}
			r := Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: c.line, Cwd: c.cwd}, nil, w.d)
			if (r.Deny != "") != c.denied {
				t.Errorf("%q from %s: denied %q, want denied %v", c.line, c.cwd, r.Deny, c.denied)
			}
		})
	}
}

// What a push carries is read where it runs: a docs-only push from another
// folder goes through, though the session's own folder carries code.
func TestADocsPushIsReadInItsOwnFolder(t *testing.T) {
	t.Parallel()
	w := newGuardWorld(t, "builder-2", pausedFile)
	w.d.Remote = func(context.Context, string) (string, error) { return "acme/shop", nil }
	w.d.Outgoing = func(_ context.Context, dir string) ([]string, error) {
		if strings.HasSuffix(slashed(dir), "/docs-wt") {
			return []string{"docs/a.md"}, nil
		}
		return []string{"main.go"}, nil
	}
	if r := Gate(bashEvent("git -C /c/work/docs-wt push"), nil, w.d); r.Deny != "" {
		t.Errorf("a docs-only push of another folder was refused: %q", r.Deny)
	}
	if r := Gate(bashEvent("git push"), nil, w.d); r.Deny == "" {
		t.Error("the session's code push went through")
	}
}

// The landing rule reads the default branch and the commits where the push
// runs: a push of a proven tree from another folder lands, and one of an
// unproven tree is held, whatever the session's own folder has. A folder that
// can't be read is held where the roster asks for a verdict.
//
// What it costs when this fails: an unproven tree lands on a default branch
// because the session sits in a clone whose tip is proven.
func TestALandingIsReadInTheFolderThePushRunsIn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, line string
		denied     bool
	}{
		{"the session's proven tree", "git push origin HEAD:main", false},
		{"git -C an unproven tree", "git -C /c/work/unproven push origin HEAD:main", true},
		{"cd to an unproven tree", "cd /c/work/unproven && git push origin HEAD:main", true},
		{"git -C a proven tree", "cd /c/work/unproven && git -C /c/work/shop push origin HEAD:main", false},
		{"a folder the shell expands", `git -C "$OTHER" push origin HEAD:main`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newGuardWorld(t, "builder-2", `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`)
			load := w.d.Load
			w.d.Load = func(name string) (*Project, error) {
				p, err := load(name)
				if err == nil {
					p.Tree.Formation.Gate = &formation.Gate{LandRequires: formation.LandVerdict}
				}
				return p, err
			}
			w.d.Default = func(context.Context, string) (string, error) { return "main", nil }
			w.d.Runs = func(*formation.Formation, formation.Runs) (spec.RunSource, error) {
				return nil, errors.New("not read here")
			}
			w.d.Recent = func(_ context.Context, dir, _ string, _ int) ([]spec.Commit, error) {
				if strings.HasSuffix(slashed(dir), "/unproven") {
					return []spec.Commit{{SHA: "c3c3c3c3c3c3c3", Tree: "3333333333"}}, nil
				}
				return []spec.Commit{{SHA: "c2c2c2c2c2c2c2", Tree: "2222222222"}}, nil
			}
			w.d.Proofs = func(context.Context, *formation.Formation, time.Time, func(*formation.Formation, formation.Runs) (spec.RunSource, error)) (func(string) bool, []string) {
				return func(tree string) bool { return tree == "2222222222" }, nil
			}
			if r := Gate(bashEvent(c.line), nil, w.d); (r.Deny != "") != c.denied {
				t.Errorf("%q: denied %q, want denied %v", c.line, r.Deny, c.denied)
			}
		})
	}
}

// Where the separator is \, a cd to Git Bash's /c/other is a push judged in
// C:/other, the folder the system knows.
//
// What it costs when this fails: a push the phase lets through is refused,
// its folder read under a name the system does not know.
func TestAPushAfterAGitBashCdIsJudgedOnItsDrive(t *testing.T) {
	t.Parallel()
	if filepath.Separator != '\\' {
		t.Skip("only where the separator is a backslash does Git Bash name a drive /c")
	}
	var asked []string
	w := newGuardWorld(t, "builder-2", pausedFile)
	w.d.Remote = func(_ context.Context, dir string) (string, error) {
		asked = append(asked, slashed(dir))
		if slashed(dir) == "C:/other" {
			return "acme/hq", nil
		}
		return "", errors.New("no such folder")
	}
	r := Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: "cd /c/other && git push", Cwd: `C:\work\shop`}, nil, w.d)
	if r.Deny != "" {
		t.Errorf("a push of an allowed repo was refused, its repo asked in %q: %q", asked, r.Deny)
	}
}

// A folder a line names is read as the system names it before it is joined to
// the session's: on Windows Git Bash's /c/repo is C:/repo, and one with no
// drive, which only the shell can place, can't be read, so a push from it is
// refused. Elsewhere each is the folder it says.
//
// What it costs when this fails: on Windows a push of a held repo named by
// its whole folder is judged in a folder that is not there.
func TestAFolderIsReadAsTheSystemNamesIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		cwd, to string
		sep     rune
		want    string
		read    bool
	}{
		{"D:/work/shop", "/c/repo", '\\', "C:/repo", true},
		{"D:/work/shop", "/tmp/repo", '\\', "/tmp/repo", false},
		{"D:/work/shop", "", '\\', "D:/work/shop", true},
		{"/work/shop", "/c/repo", '/', "/c/repo", true},
		{"/work/shop", "/tmp/repo", '/', "/tmp/repo", true},
		{"/work/shop", "../repo", '/', "/work/repo", true},
		{"", "../repo", '/', "../repo", false},
	} {
		at, unread := folderAt(c.cwd, c.to, c.sep)
		if slashed(at) != c.want || (unread == "") != c.read {
			t.Errorf("%q from %q where the separator is %q: %q, unread %q; want %q, read %v", c.to, c.cwd, c.sep, at, unread, c.want, c.read)
		}
	}
}

func slashed(dir string) string { return strings.ReplaceAll(dir, `\`, "/") }
