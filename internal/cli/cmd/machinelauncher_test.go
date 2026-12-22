package cmd

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A roster that names superset starts its agents under tmux on a machine
// whose machine.toml says so, with skein.toml as it was, and doctor says which
// launcher is used and which file named it. With no [launcher] the same roster
// makes the superset launcher.
//
// What it costs when this fails: the machine without the roster's launcher
// starts nothing, or runs on one doctor does not name.
func TestAStartTakesTheMachinesLauncherOverTheRosters(t *testing.T) { //nolint:paralleltest // serial: newProject swaps the package's seams and sets the environment
	p := newProject(t, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"superset\"\ncap = 2\n\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/acme\" }\n")
	p.worktree(t, "builder")
	var made []string
	swap(t, &launcherFor, func(name string, _ spec.LauncherOptions) (spec.Launcher, error) {
		made = append(made, name)
		return p.fake, nil
	})
	before, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	r := ReadDoctor(context.Background(), time.Now, p.file)
	if !slices.Contains(made, "superset") || slices.Contains(made, "tmux") {
		t.Fatalf("with no [launcher] the launchers made are %v, want superset alone", made)
	}
	if out, _ := capture(t, func() int { printDoctor(r); return 0 }); !strings.Contains(out, "superset, from skein.toml:4") {
		t.Errorf("doctor does not say the roster's launcher is used:\n%s", out)
	}

	writeMachine(t, "[launcher]\nkind = \"tmux\"\n")
	made = nil
	dryRun(t, false)
	if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	if len(p.starts()) != 1 || !slices.Contains(made, "tmux") || slices.Contains(made, "superset") {
		t.Errorf("started %v on the launchers %v, want builder on tmux alone", p.starts(), made)
	}
	r = ReadDoctor(context.Background(), time.Now, p.file)
	if out, _ := capture(t, func() int { printDoctor(r); return 0 }); !strings.Contains(out, "tmux, from machine.toml:2, over superset in skein.toml:4") {
		t.Errorf("doctor does not say the machine's launcher is used:\n%s", out)
	}
	if after, err := os.ReadFile(p.file); err != nil || string(after) != string(before) {
		t.Errorf("skein.toml changed: %v\n%s", err, after)
	}
}
