package hook

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-gitrun/gitenv/gittest"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/tooling/isolate"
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

// The gate refuses a push whose repo it could not read in time to say
// whether it holds the fleet's roster, naming the read, and a read that
// answered "another repo" in time passes as a push of another repo did.
// The roster's repo and the clones are real; the time runs out on the
// hook's own deadline, here a millisecond, so no limit is set for the
// package.
//
// What it costs when this fails: on a slow machine a roster push the gate
// never read goes through as some other repo's (R9: the gate fails closed).
func TestAPushWhoseRepoIsNotReadInTimeIsRefused(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folder with t.Setenv
	x := newFixture(t, "hub", "building")
	x.d.Default = func(context.Context, string) (string, error) { return "main", nil }
	root := isolate.TempDir(t)
	home, fleet, shop := filepath.Join(root, "home"), filepath.Join(root, "fleet"), filepath.Join(root, "shop")
	if err := os.CopyFS(home, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	gittest.Init(t, home)
	gittest.Commit(t, home, "good")
	gittest.Clone(t, home, fleet, 0)
	gittest.Clone(t, home, shop, 0)
	for d, url := range map[string]string{home: "https://example.com/acme/hq.git", fleet: "https://example.com/acme/hq.git", shop: "https://example.com/acme/shop.git"} {
		gittest.SetConfig(t, d, "remote.origin.url", url)
	}
	late := false
	x.d.PushedRoster = func(ctx context.Context, project, dir, src string, commits bool) (bool, error) {
		if late {
			c, cancel := context.WithTimeout(ctx, time.Millisecond)
			defer cancel()
			<-c.Done()
			ctx = c
		}
		return pushedRoster(ctx, x.d.Dirs, rosterOf{project, filepath.Join(home, "skein.toml")}, dir, src, commits)
	}
	push := func(dir string) string {
		x.run("PreToolUse", GuardGate, bash("git -C "+dir+" push origin HEAD:main"))
		return denied(t, x)
	}

	if r := push(fleet); strings.Contains(r, hooks.ErrRosterUnread.Error()) {
		t.Errorf("a push of the roster's repo read in time was refused as unread: %q", r)
	}
	inTime := push(shop)
	wired := x.d.PushedRoster
	x.d.PushedRoster = func(context.Context, string, string, string, bool) (bool, error) { return false, nil }
	if other := push(shop); inTime != other {
		t.Errorf("a push of another repo read in time: %q; as another repo's it was %q", inTime, other)
	}
	x.d.PushedRoster = wired

	late = true
	for _, dir := range []string{fleet, shop} {
		r := push(dir)
		for _, w := range []string{hooks.ErrRosterUnread.Error(), "git remote", context.DeadlineExceeded.Error()} {
			if !strings.Contains(r, w) {
				t.Errorf("a push from %s whose repo was not read in time: %q, want it refused naming %q", filepath.Base(dir), r, w)
			}
		}
	}
}
