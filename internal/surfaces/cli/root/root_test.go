package root

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/kernel/names"
)

// The tree holds every command package names names, at the path it gives, so
// a rename there renames it everywhere, and no name the scaffold had.
func TestTheTreeHoldsEveryNamedCommand(t *testing.T) { //nolint:paralleltest // the test below renames a command while it runs
	tree := newRoot("v0.1.0", "6b0dd94")
	for _, path := range append(names.Commands(), names.Fleet, names.Team, names.Kind, names.Hook+" "+names.HookList) {
		if c, _, err := tree.Find(names.Argv(path)); err != nil || pathOf(c) != path {
			t.Errorf("no skein %s: %v", path, err)
		}
	}
	for _, gone := range []string{"apply", "install", "spawn", "roster", "brief"} {
		if c, _, err := tree.Find([]string{gone}); err == nil && c != tree {
			t.Errorf("%s is still a command", gone)
		}
	}
}

// Every command that changes something is a dry run until --apply.
func TestEveryChangeWaitsForApply(t *testing.T) {
	tree := newRoot("", "")
	for _, name := range []string{names.Init, names.Up, names.Down, names.Forget, names.Start, names.Run, names.Stop, names.Park, names.Send, names.Assign, names.EngineStop} {
		c, _, err := tree.Find(names.Argv(name))
		if err != nil || c.Flags().Lookup("apply") == nil {
			t.Errorf("%s has no --apply", name)
		}
	}
}

var placeholder = regexp.MustCompile(`\{[a-z]+\}`)

// No help text shows a {key} that Expand should have filled in.
func TestNoHelpShowsAPlaceholder(t *testing.T) {
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, text := range []string{c.Long, c.Short, c.Use} {
			if m := placeholder.FindString(text); m != "" && slices.Contains(names.Keys(), strings.Trim(m, "{}")) {
				t.Errorf("%s shows %s", c.CommandPath(), m)
			}
		}
		for _, k := range c.Commands() {
			walk(k)
		}
	}
	walk(newRoot("", ""))
}

// A rename in package names reaches the tree and the help that names it.
func TestARenameIsOneLine(t *testing.T) {
	was := names.Up
	t.Cleanup(func() { names.Up = was })
	names.Up = "fleet converge"
	tree := newRoot("", "")
	c, _, err := tree.Find([]string{"fleet", "converge"})
	if err != nil || c.Name() != "converge" {
		t.Fatalf("%v", err)
	}
	made, _, _ := tree.Find([]string{names.Fleet})
	if !strings.Contains(made.Long, "skein fleet converge") {
		t.Errorf("fleet's help still names the old command:\n%s", made.Long)
	}
}

func TestBannerAndHelpFollowTheCommand(t *testing.T) {
	tree := newRoot("", "")
	for _, c := range []struct {
		args   []string
		banner bool
	}{
		{nil, true},
		{[]string{"fleet", "init"}, true},
		{[]string{"fleet", "init", "--json"}, false},
		{[]string{"agent"}, false},
		{[]string{"fleet"}, false},
		{[]string{"fleet", "start"}, false},
		{[]string{"fleet", "start", "--watch"}, false},
		{[]string{"nosuchcommand"}, false},
		{[]string{"agent", "--json"}, false},
		{[]string{"version"}, false},
		{[]string{"hook", "claude", "SessionStart"}, false},
		{[]string{"hook", "claude", "PreToolUse", "gate"}, false},
		{[]string{"hook", "claude", "--help"}, true},
		{[]string{"hook", "list"}, false},
		{[]string{"completion", "zsh"}, false},
		{[]string{"agent", "start", "--help"}, true},
	} {
		if got := wantsBanner(tree, c.args); got != c.banner {
			t.Errorf("%v: banner %v", c.args, got)
		}
	}
}
