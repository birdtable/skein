package hooks

import (
	"context"
	"errors"
	"path"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// pausedGate is the gate's answer to line in a session whose folder is the
// one repo a paused phase lets through.
func pausedGate(t *testing.T, line string) spec.Reply {
	t.Helper()
	w := newGuardWorld(t, "builder-2", pausedFile)
	w.d.Remote = func(_ context.Context, dir string) (string, error) {
		if path.Clean(undriven(dir)) == "/work/hq" {
			return "acme/hq", nil
		}
		return "", errors.New("no such folder")
	}
	return Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: line, Cwd: whole("/work/hq")}, nil, w.d)
}

// A push the gate cannot read the program of is held, and the refusal says to
// write it out; a line with a variable for a program that pushes nothing
// goes through.
//
// What it costs when this fails: a push the phase holds goes unjudged, or an
// ordinary test run is refused.
func TestAPushByAProgramTheGateCannotReadIsHeld(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line   string
		denied bool
	}{
		{"$g push", true},
		{`"$G" -C /work/shop push origin x`, true},
		{"$SH -c 'git push'", true},
		{`sh -c "$g push"`, true},
		{"bash $o -c 'git push'", true},
		{`"$(command -v git)" push`, true},
		{"env $g push", true},
		{"skein job a -- $g push", true},
		{"$GO test ./...", false},
		{`"$GO" test ./internal/push/... -run TestAPush`, false},
		{`"$TOOLS/lint" run`, false},
		{`[ "$1" = push ] && echo yes`, false},
		{`bash "$ROOT/run.sh" test`, false},
		{`echo "$g push"`, false},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Parallel()
			r := pausedGate(t, c.line)
			if (r.Deny != "") != c.denied {
				t.Fatalf("%q: denied %q, want denied %v", c.line, r.Deny, c.denied)
			}
			if c.denied && !strings.Contains(r.Deny, "git -C <path> push <remote> <branch>") {
				t.Errorf("%q: the refusal does not say how to write the push: %q", c.line, r.Deny)
			}
		})
	}
}

// A gated command in a variable's text is held where the line runs it, and the refusal names the
// variable and says to write the command out; a message that only speaks of a push goes through.
//
// What it costs when this fails: a push the phase holds goes unjudged, or a commit is refused for
// its message.
func TestAPushInAVariablesTextIsHeld(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line   string
		denied bool
	}{
		{"x='git push'; $x", true},
		{`x='git push'; eval "$x"`, true},
		{`m='git push later'; git commit -m "$m"`, false},
		{"x='git status'; $x", false},
		{"x='git  push \"a'; eval \"$x\"", true},
		{"x='{git,a}{b,c} push'; eval \"$x\"", true},
		{"x='ls $(# a\ntrue)'; bash -c \"$x\"", true},
		{"x='it is \"so'; echo \"$x\"", false},
		{"x='/w/a (b)/tool'; \"$x\" run", false},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Parallel()
			r := pausedGate(t, c.line)
			if (r.Deny != "") != c.denied {
				t.Fatalf("%q: denied %q, want denied %v", c.line, r.Deny, c.denied)
			}
			if c.denied && (!strings.Contains(r.Deny, "the text of $x") || !strings.Contains(r.Deny, "write the command itself on the line")) {
				t.Errorf("%q: the refusal does not name the variable, or what to write: %q", c.line, r.Deny)
			}
		})
	}
}

// A line that can't be read is held in every phase, with a roster that loads
// or one that does not, whether or not a word of it names a push, and nothing
// is read for it. The refusal says what to write instead and quotes nothing of
// the line, since it is recorded.
//
// What it costs when this fails: a push in a line the gate can't read goes
// out unjudged.
func TestALineTheGateCannotReadIsHeld(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"echo 'hello",
		"git push origin main 'hello",
		"hello $(# a\ndate)",
		"alias hello=ls",
		"hello='a[$(git push)]'; echo $((hello))",
		"hello='a[$(git push)]'; [[ hello -eq 0 ]]",
		"hello='a[$(git push)]'; declare -i y=hello",
		"skein job a -- bash -c \"echo 'hello\"",
	} {
		for _, tool := range []string{ToolBash, guard.MonitorTool} {
			for _, body := range []string{pausedFile, ""} {
				w := newGuardWorld(t, "builder-2", body)
				asked := 0
				w.d.Default = func(context.Context, string) (string, error) { asked++; return "main", nil }
				w.d.PushedRoster = func(context.Context, string, string, string, bool) (bool, error) { asked++; return true, nil }
				if body == "" {
					w.d.Load = func(string) (*Project, error) { return nil, errors.New("skein.toml does not load") }
				}
				in := bashEvent(line)
				in.Tool = tool
				r := Gate(in, nil, w.d)
				if !strings.Contains(r.Deny, "can't be read") || !strings.Contains(r.Deny, "put a long text or a script in a file") || !strings.Contains(r.Deny, "git -C <path> push <remote> <branch>") {
					t.Errorf("%s %q: %q does not refuse it and say what to write", tool, line, r.Deny)
				}
				if strings.Contains(r.Deny, "hello") || asked != 0 || w.phase.Calls != 0 || len(w.events) != 1 {
					t.Errorf("%s %q: %q, %d reads for its push, the phase %d times, recorded %v", tool, line, r.Deny, asked, w.phase.Calls, w.events)
				}
			}
		}
	}
}

// After a shell setting that changes where cd goes, the folder a cd leads to
// is not known, so a push there is held.
//
// What it costs when this fails: the gate judges one folder and the shell
// pushes from another.
func TestAPushAfterACdTheTextDoesNotPlaceIsHeld(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line   string
		denied bool
	}{
		{"set -P && cd /work/hq && git push", true},
		{"set -eP; cd /work/hq && git push", true},
		{"set -o physical && cd /work/hq && git push", true},
		{"shopt -o -s physical && cd /work/hq && git push", true},
		{"bash -P -c 'cd /work/hq && git push'", true},
		{"CDPATH=/work; cd ../hq && git push", true},
		{"CDPATH=/work cd ../hq && git push", true},
		{"export CDPATH=/work && cd ../hq && git push", true},
		{"set -euo pipefail && cd /work/hq && git push", false},
		{"set -P && git push", false},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Parallel()
			if r := pausedGate(t, driven(c.line)); (r.Deny != "") != c.denied {
				t.Errorf("%q: denied %q, want denied %v", c.line, r.Deny, c.denied)
			}
		})
	}
}
