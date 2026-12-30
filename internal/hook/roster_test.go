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
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: a roster that does not load reaches the
// default branch, and then the gate holds the push that would fix it.
func TestARosterThatDoesNotLoadIsRefusedAndItsRepairGoesThrough(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folder with t.Setenv
	x := newFixture(t, "hub", "building")
	x.d.Default = func(context.Context, string) (string, error) { return "main", nil }
	fleet, shop := inShell("/work/fleet"), inShell("/work/shop")
	broken := errors.New("skein.toml:174: summary is 221 characters")
	x.d.PushedRoster = func(_ context.Context, _, dir, src string, _ bool) (bool, error) {
		switch {
		case !strings.HasSuffix(dir, "/fleet"):
			return false, nil
		case src == "bad":
			return true, broken
		}
		return true, nil
	}
	x.run("PreToolUse", GuardGate, bash("git -C "+fleet+" push origin bad:main"))
	if r := denied(t, x); !strings.Contains(r, broken.Error()) {
		t.Errorf("a broken roster was not refused with the loader's words: %q", r)
	}
	if x.run("PreToolUse", GuardGate, bash("git -C "+fleet+" push origin bad:wip")); denied(t, x) != "" {
		t.Errorf("a push to another branch was refused: %q", denied(t, x))
	}

	x.loadErr = errAny
	if x.run("PreToolUse", GuardGate, bash("git -C "+fleet+" push origin HEAD:main")); denied(t, x) != "" {
		t.Errorf("the push that repairs the roster was held: %q", denied(t, x))
	}
	for _, c := range []string{
		"git -C " + shop + " push origin HEAD:main",
		"git -C " + fleet + " push origin HEAD:main && git -C " + shop + " push",
		`git -C "$F" push origin HEAD:main`,
		"cd " + fleet + "; git push origin HEAD:main",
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
		x.run("PreToolUse", GuardGate, bash("git -C "+filepath.ToSlash(dir)+" push origin HEAD:main"))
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

// A registry of projects that can't be read leaves the gate not knowing
// which roster to judge: a push to the default branch is refused, naming
// the registry, where a registry read that holds no such project passes as
// before.
//
// What it costs when this fails: while the Engine's registry does not
// answer, a broken roster reaches the default branch unjudged (R9).
func TestAPushIsRefusedWhenTheRegistryIsUnread(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folder with t.Setenv
	x := newFixture(t, "hub", "building")
	x.d = FromRegistry(x.d, x.d.Dirs)
	x.d.Default = func(context.Context, string) (string, error) { return "main", nil }
	line := bash("git -C " + inShell("/work/fleet") + " push origin HEAD:main")

	x.run("PreToolUse", GuardGate, line)
	if r := denied(t, x); strings.Contains(r, hooks.ErrRosterUnread.Error()) {
		t.Errorf("a registry read that holds no such project refused the push as unread: %q", r)
	}
	rows, ok := projectfake.At(x.d.Dirs.State).(*projectfake.Projects)
	if !ok {
		t.Fatal("the registry is not the fake")
	}
	rows.Down = errors.New("the Engine did not answer")
	t.Cleanup(func() { rows.Down = nil })
	x.run("PreToolUse", GuardGate, line)
	r := denied(t, x)
	for _, w := range []string{hooks.ErrRosterUnread.Error(), "the list of fleets", "the Engine did not answer"} {
		if !strings.Contains(r, w) {
			t.Errorf("a push with the registry unread: %q, want it refused naming %q", r, w)
		}
	}
}

// A push from the roster's repo whose default branch, or whose push words,
// the gate could not read is refused, naming what was not read: where it
// lands is not known. The same push from another repo passes as it did.
//
// What it costs when this fails: a roster push the gate could not place
// goes through unjudged (R9).
func TestAPushFromTheRostersRepoThatIsNotPlacedIsRefused(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folder with t.Setenv
	x := newFixture(t, "hub", "building")
	fleet, shop := inShell("/work/fleet"), inShell("/work/shop")
	fleetOnly := func(_ context.Context, _, dir, _ string, _ bool) (bool, error) {
		return strings.HasSuffix(dir, "/fleet"), nil
	}
	none := func(context.Context, string, string, string, bool) (bool, error) { return false, nil }
	unreadDefault := func(context.Context, string) (string, error) {
		return "", errors.New("git symbolic-ref: no origin/HEAD")
	}
	for _, c := range []struct {
		name, line, want string
		def              func(context.Context, string) (string, error)
	}{
		{"an unread default branch", "push origin HEAD:main", "its default branch was not read: git symbolic-ref: no origin/HEAD", unreadDefault},
		{"a push of every branch", "push --all origin", "the line's push could not be read whole", func(context.Context, string) (string, error) { return "main", nil }},
	} {
		x.d.Default = c.def
		x.d.PushedRoster = fleetOnly
		x.run("PreToolUse", GuardGate, bash("git -C "+fleet+" "+c.line))
		if r := denied(t, x); !strings.Contains(r, c.want) {
			t.Errorf("%s from the roster's repo: %q, want it refused naming %q", c.name, r, c.want)
		}
		x.run("PreToolUse", GuardGate, bash("git -C "+shop+" "+c.line))
		shop := denied(t, x)
		x.d.PushedRoster = none
		x.run("PreToolUse", GuardGate, bash("git -C "+shop+" "+c.line))
		if before := denied(t, x); shop != before {
			t.Errorf("%s from another repo: %q; as another repo's it was %q", c.name, shop, before)
		}
	}
}
