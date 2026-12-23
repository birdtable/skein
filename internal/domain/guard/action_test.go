package guard

import (
	"strings"
	"testing"
)

// TestActionDigest is the action digest's gate: the same push with other flags, git's
// own options, an environment variable, or a temp folder's name digests
// alike, and a push to another branch or remote, another rule, or another
// command digests apart. A line no shell reads digests as unread under its
// rule: alike for the same rule, apart from an empty target and from any
// read action (R9). A file's path is cleaned and a temp folder's path is
// one placeholder.
//
// What it costs when this fails: repeated refusals of one action count as
// many, and the guard that acts on a repeat never sees it, or two actions
// count as one.
func TestActionDigest(t *testing.T) {
	t.Parallel()
	const push = "git push *"
	temp := func(p string) bool { return strings.HasPrefix(p, "/scratch/") } // a machine whose temp folder is /scratch
	digest := func(rule, line string) string { return LineAction(rule, line, temp).Digest() }
	main := digest(push, "git push origin main")
	for _, line := range []string{
		"git push --force origin main",
		"git push -f --no-verify-not-a-flag-we-read origin main",
		"git push -o ci.skip origin main",
		"git push origin main:main",
		"git push origin +main",
		"GIT_TRACE=1 git -C /scratch/tmp.Xy12ab push origin main",
		"cd /scratch/9z/abc/T && git push origin refs/heads/main",
	} {
		if got := digest(push, line); got != main {
			t.Errorf("%q digests %s, apart from git push origin main's %s (%+v)", line, got, main, LineAction(push, line, temp))
		}
	}
	for _, line := range []string{
		"git push origin feature",
		"git push upstream main",
		"git push origin main feature",
		"git push",
	} {
		if got := digest(push, line); got == main {
			t.Errorf("%q digests alike with git push origin main (%+v)", line, LineAction(push, line, temp))
		}
	}
	if digest("kill", "git push origin main") == main {
		t.Error("another rule's refusal of the same line digests alike")
	}

	// Any other command: its options out, its volatile words as placeholders.
	rm := digest("rm *", "rm -rf /scratch/tmp.abc123/build")
	for _, line := range []string{"rm -r /scratch/tmp.zzz999/build", "rm /scratch/other"} {
		if digest("rm *", line) != rm {
			t.Errorf("%q digests apart from rm -rf of a temp folder (%+v)", line, LineAction("rm *", line, temp))
		}
	}
	if digest("rm *", "rm -rf build") == rm {
		t.Error("rm of the worktree's build digests alike with rm of a temp folder")
	}
	sleep := digest("kill", "kill -9 48213")
	if digest("kill", "kill -TERM 9921") != sleep || digest("kill", "kill 1a2b3c4d5e") != digest("kill", "kill 9f8e7d6c5b") {
		t.Error("a pid or an id is not a placeholder")
	}

	// R9: unread is its own mark, never the empty target.
	unread := LineAction(push, "git push 'origin main", temp)
	if !unread.Unread || unread.Target != "" {
		t.Fatalf("an unterminated quote reads: %+v", unread)
	}
	if unread.Digest() == (Action{Rule: push}).Digest() || unread.Digest() == main {
		t.Error("an unread line digests as an empty target, or as a read push")
	}
	if digest(push, "git push \"x") != unread.Digest() || digest("kill", "git push 'x") == unread.Digest() {
		t.Error("unread lines of one rule digest apart, or of two rules alike")
	}
	if !LineAction(push, "", temp).Unread {
		t.Error("a line that runs nothing is read")
	}

	// A path: cleaned, and a temp folder's as one placeholder.
	if PathAction("tool:Write", "/repo/./docs/../go.mod", temp).Digest() != PathAction("tool:Write", "/repo/go.mod", temp).Digest() {
		t.Error("an uncleaned path digests apart")
	}
	if PathAction("tool:Write", "/scratch/a/x", temp).Digest() != PathAction("tool:Write", "/scratch/b/y", temp).Digest() {
		t.Error("two temp paths digest apart")
	}
	if !PathAction("tool:Write", "", temp).Unread {
		t.Error("an empty path is read")
	}

	// The form is stable: a stored digest is 16 hex digits of form, rule and target.
	if d := main; len(d) != 16 || strings.Trim(d, "0123456789abcdef") != "" {
		t.Errorf("digest %q is not 16 hex digits", d)
	}
	if got, want := LineAction(push, "git push --force origin main", temp), (Action{Rule: push, Target: "git push origin main"}); got != want {
		t.Errorf("the push's action = %+v, want %+v", got, want)
	}
}
