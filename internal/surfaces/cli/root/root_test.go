package root

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/kernel/names"
)

// Every command skein has is in the tree, under the name
// package names gives it, so a rename there renames it everywhere, and the
// commands it retired are gone.
func TestTheTreeHoldsD15sCommands(t *testing.T) {
	tree := newRoot("v0.1.0", "6b0dd94")
	got := map[string]*cobra.Command{}
	for _, c := range tree.Commands() {
		got[c.Name()] = c
	}
	for _, name := range []string{names.Init, names.Setup, names.Up, names.Plan, names.Start, names.Run,
		names.Stop, names.Open, names.Release, names.Send, names.Assign, names.Status, names.Usage, names.View,
		names.Check, names.Doctor, names.Hook, names.Version} {
		if got[name] == nil {
			t.Errorf("no %s command", name)
		}
	}
	for _, gone := range []string{"apply", "install", "spawn", "roster", "brief"} {
		if got[gone] != nil {
			t.Errorf("%s is still a command", gone)
		}
	}
	if c, _, err := tree.Find([]string{names.PS}); err != nil || c.Name() != names.Status {
		t.Errorf("%s is not status: %v", names.PS, err)
	}
	if c, _, err := tree.Find([]string{names.Hook, names.List}); err != nil || c.Name() != names.List {
		t.Errorf("no hook list: %v", err)
	}
}

// Every command that changes something is a dry run until --apply.
func TestEveryChangeWaitsForApply(t *testing.T) {
	tree := newRoot("", "")
	for _, name := range []string{names.Init, names.Setup, names.Up, names.Start, names.Run, names.Stop, names.Release, names.Wait, names.Send, names.Assign} {
		c, _, err := tree.Find([]string{name})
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
	names.Up = "converge"
	tree := newRoot("", "")
	c, _, err := tree.Find([]string{"converge"})
	if err != nil || c.Name() != "converge" {
		t.Fatalf("%v", err)
	}
	setup, _, _ := tree.Find([]string{names.Setup})
	if !strings.Contains(setup.Long, "skein converge --apply") {
		t.Errorf("setup's help still names the old command:\n%s", setup.Long)
	}
}

func TestBannerAndHelpFollowTheCommand(t *testing.T) {
	tree := newRoot("", "")
	for _, c := range []struct {
		args   []string
		banner bool
	}{
		{nil, true},
		{[]string{"init"}, true},
		{[]string{"setup"}, true},
		{[]string{"setup", "--json"}, false},
		{[]string{"status"}, false},
		{[]string{"plan"}, false},
		{[]string{"up"}, false},
		{[]string{"view"}, false},
		{[]string{"up", "--watch"}, false},
		{[]string{"nosuchcommand"}, false},
		{[]string{"status", "--json"}, false},
		{[]string{"version"}, false},
		{[]string{"hook", "claude", "SessionStart"}, false},
		{[]string{"hook", "claude", "PreToolUse", "gate"}, false},
		{[]string{"hook", "claude", "--help"}, true},
		{[]string{"hook", "list"}, false},
		{[]string{"ps", "--json"}, false},
		{[]string{"completion", "zsh"}, false},
		{[]string{"start", "--help"}, true},
	} {
		if got := wantsBanner(tree, c.args); got != c.banner {
			t.Errorf("%v: banner %v", c.args, got)
		}
	}
}
