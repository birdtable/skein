package hooks

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A held push is judged in the folder it runs in, which cd and git -C
// name, not the session's: the repo, what the push carries and its default
// branch are read there. A folder that can't be read refuses (R9). The
// session is in /work/shop, whose repo the paused phase holds; /work/hq is
// the one repo it lets through.
//
// What it costs when this fails: a push of a held repo lands from a session
// that sits in an allowed one, and a push the phase lets through is refused.
func TestAHeldPushIsJudgedInTheFolderItRunsIn(t *testing.T) {
	t.Parallel()
	repos := map[string]string{"/work/shop": "acme/shop", "/work/hq": "acme/hq", "/work/shop-wt": "acme/shop"}
	for _, c := range []struct {
		name, cwd, line string
		denied          bool
	}{
		{"git -C an allowed repo", "/work/shop", "git -C /work/hq push", false},
		{"git -C a held repo", "/work/hq", "git -C /work/shop push", true},
		{"git -C relative", "/work/shop", "git -C ../hq push", false},
		{"cd to an allowed repo", "/work/shop", "cd /work/hq && git push", false},
		{"cd to an allowed repo, piped", "/work/shop", "cd ../hq && git push 2>&1 | tail -3", false},
		{"cd to a held repo", "/work/hq", "cd /work/shop && git push", true},
		{"a push in a worktree", "/work/hq", "git -C /work/shop-wt push -u origin HEAD", true},
		{"a second push of the line", "/work/hq", "git push && git -C /work/shop push", true},
		{"a cd that may not have taken effect", "/work/shop", "cd /work/hq; git push", true},
		{"a cd in a subshell", "/work/shop", "(cd /work/hq) && git push", true},
		{"a cd in another shell", "/work/shop", `bash -c "cd /work/hq" && git push`, true},
		{"a push after a cd's chain failed", "/work/shop", "cd /work/hq && git push || git push", true},
		{"a folder the shell expands", "/work/hq", "cd $OTHER && git push", true},
		{"a folder that is no repo", "/work/hq", "git -C /work/gone push", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newGuardWorld(t, "builder-2", pausedFile)
			w.d.Remote = func(_ context.Context, dir string) (string, error) {
				if r, ok := repos[slashed(dir)]; ok {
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
	if r := Gate(bashEvent("git -C /work/docs-wt push"), nil, w.d); r.Deny != "" {
		t.Errorf("a docs-only push of another folder was refused: %q", r.Deny)
	}
	if r := Gate(bashEvent("git push"), nil, w.d); r.Deny == "" {
		t.Error("the session's code push went through")
	}
}

func slashed(dir string) string { return strings.ReplaceAll(dir, `\`, "/") }
