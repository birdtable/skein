package hook

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A push named by its whole folder is judged in that folder, as the session's
// shell writes it: on Windows Git Bash's /c/fleet, or C:/fleet after a cd.
//
// What it costs when this fails: the roster's repo is looked for in a folder
// that is not there, and a roster that does not load is pushed.
func TestAPushIsJudgedInTheFolderItsShellNames(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folder with t.Setenv
	x := newFixture(t, "hub", "building")
	x.d.Default = func(context.Context, string) (string, error) { return "main", nil }
	var asked []string
	x.d.PushedRoster = func(_ context.Context, _, dir, _ string, _ bool) (bool, error) {
		asked = append(asked, dir)
		return true, errAny
	}
	fleet := isolate.TempDir(t)
	whole := filepath.ToSlash(fleet)
	inBash := whole // where a drive names no folder, the shell's name is the system's
	if vol := filepath.VolumeName(fleet); vol != "" {
		inBash = "/" + strings.ToLower(vol[:1]) + strings.TrimPrefix(whole, vol)
	}
	for _, line := range []string{
		"git -C " + inBash + " push origin HEAD:main",
		"cd " + inBash + " && git push origin HEAD:main",
		"cd sub && git -C " + whole + " push origin HEAD:main",
	} {
		asked = nil
		x.run("PreToolUse", GuardGate, bash(line))
		if len(asked) != 1 || !sameFile(asked[0], fleet) {
			t.Errorf("%q: judged in %q, want %q alone", line, asked, fleet)
		}
		if r := denied(t, x); !strings.Contains(r, errAny.Error()) {
			t.Errorf("%q: a roster that does not load was not refused: %q", line, r)
		}
	}
}
