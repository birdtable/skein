package hook

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// What it costs when this fails: a roster that does not load reaches the
// default branch, and then the gate holds the push that would fix it.
func TestARosterThatDoesNotLoadIsRefusedAndItsRepairGoesThrough(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folder with t.Setenv
	x := newFixture(t, "hub", "building")
	x.d.Default = func(context.Context, string) (string, error) { return "main", nil }
	broken := errors.New("skein.toml:174: summary is 221 characters")
	x.d.PushedRoster = func(_ context.Context, _, dir, src string, _ bool) (bool, error) {
		switch {
		case dir != "/fleet":
			return false, nil
		case src == "bad":
			return true, broken
		}
		return true, nil
	}
	x.run("PreToolUse", GuardGate, bash("git -C /fleet push origin bad:main"))
	if r := denied(t, x); !strings.Contains(r, broken.Error()) {
		t.Errorf("a broken roster was not refused with the loader's words: %q", r)
	}
	if x.run("PreToolUse", GuardGate, bash("git -C /fleet push origin bad:wip")); denied(t, x) != "" {
		t.Errorf("a push to another branch was refused: %q", denied(t, x))
	}

	x.loadErr = errAny
	if x.run("PreToolUse", GuardGate, bash("git -C /fleet push origin HEAD:main")); denied(t, x) != "" {
		t.Errorf("the push that repairs the roster was held: %q", denied(t, x))
	}
	for _, c := range []string{
		"git -C /shop push origin HEAD:main",
		"git -C /fleet push origin HEAD:main && git -C /shop push",
		`git -C "$F" push origin HEAD:main`,
		"cd /fleet; git push origin HEAD:main",
	} {
		if x.run("PreToolUse", GuardGate, bash(c)); !strings.Contains(denied(t, x), "the roster could not be read") {
			t.Errorf("%q went through with the roster unread: %q", c, denied(t, x))
		}
	}
}
