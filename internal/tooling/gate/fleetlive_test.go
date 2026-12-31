package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/adapters/dirs"
	kernelspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Test (v0.5.1; a run on a machine with a fleet ended its live Engine):
// beside a live fleet new-tests runs no package of the acceptance suite and
// none whose tests import enginetest, says so, and runs the others; with no
// fleet it runs them all.
//
// What it costs when this fails: a push starts and stops Engines beside the
// one the fleet runs on, and can end it.
func TestNewTestsLeavesTheEnginesPackagesOutBesideALiveFleet(t *testing.T) {
	t.Parallel()
	const test = "func TestA(t *testing.T) {}\n"
	files := map[string]string{
		"internal/tooling/acceptance/a_test.go": "package a\n\nimport \"testing\"\n\n" + test,
		"internal/drives/d_test.go":             "package d\n\nimport (\n\t\"testing\"\n\n\t_ \"github.com/birdtable/skein/internal/tooling/acceptance/enginetest\"\n)\n\n" + test,
		"internal/plain/p_test.go":              "package p\n\nimport \"testing\"\n\n" + test,
	}
	for _, c := range []struct {
		live string
		ran  int
	}{{"an Engine runs on this machine", 1}, {"", 3}} {
		dir := isolate.TempDir(t)
		diff := ""
		for name, src := range files {
			f := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			diff += "+++ b/" + filepath.ToSlash(f) + "\n@@ -0,0 +1,20 @@\n"
		}
		if err := os.WriteFile(filepath.Join(dir, "new-tests.diff"), []byte(diff), 0o600); err != nil {
			t.Fatal(err)
		}
		var asked []string
		run := func(_ context.Context, args []string) ([]byte, error) {
			pkg := args[len(args)-1]
			if strings.Contains(strings.Join(args, " "), "-count=2") {
				asked = append(asked, pkg)
			}
			var out []string
			for range newTestRuns {
				out = append(out, `{"Action":"pass","Package":"p","Test":"TestA"}`)
			}
			return events(out...), nil
		}
		var out, errs strings.Builder
		code := newTests(t.Context(), dir, []string{"-timeout", "60s", filepath.Join(dir, "new-tests.diff")},
			testDoors{run, func() string { return c.live }}, &lines{w: &out}, &lines{w: &errs})
		if code != 0 || len(asked) != c.ran {
			t.Errorf("live %q: exit %d, ran %v, want %d packages:\n%s%s", c.live, code, asked, c.ran, out.String(), errs.String())
		}
		left, _ := readIn(dir, newTestsLeft)
		for _, pkg := range []string{"internal/tooling/acceptance", "internal/drives"} {
			if got := strings.Contains(left, pkg); got != (c.live != "") {
				t.Errorf("live %q: the summary's file names %s: %v:\n%s", c.live, pkg, got, left)
			}
		}
	}
}

// Test: a fleet is live while the Engine's lock is held, and not with no lock.
//
// What it costs when this fails: new-tests runs beside the fleet, or leaves
// the Engine's packages out on a machine with none.
func TestAFleetIsLiveWhileTheEnginesLockIsHeld(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	getenv := env(map[string]string{appdirs.HomeVar: home, isolate.FolderVars().State: filepath.Join(home, "state")})
	if got := fleetLive(getenv); got != "" {
		t.Errorf("with no lock: %q, want none", got)
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(d.State, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d.State, kernelspec.EngineLockName)
	l, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if got := fleetLive(getenv); !strings.Contains(got, "Engine") {
		t.Errorf("with the lock held: %q, want it to say an Engine runs", got)
	}
}
