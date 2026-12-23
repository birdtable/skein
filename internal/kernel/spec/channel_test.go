package spec

import (
	"errors"
	"slices"
	"testing"
)

// A RemoteChannel runs only what Allowed passes: skein's read-only commands, and
// never one that writes, one with --apply, a shell or another program.
//
// What it costs when this fails: the Engine's pull over ssh becomes a
// way to run anything on a remote, a write included, through
// a port that promises a read.
func TestChannelAllowed(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{
		{"agent"},
		{"agent", "--json"},
		{"fleet"},
		{"fleet", "list"},
		{"fleet", "show", "--file", "skein.toml"},
		{"fleet", "check"},
		{"fleet", "usage"},
		{"agent", "show", "hub"},
		{"agent", "diff", "hub"},
		{"kind", "show", "builder"},
		{"doctor"},
		{"version"},
		{"proven", "abc123"},
	} {
		c, err := Allowed(argv)
		if err != nil || !slices.Equal(c.Argv(), argv) || c.IsZero() {
			t.Errorf("%v: refused (%v), or became %v", argv, err, c.Argv())
		}
	}
	for _, argv := range [][]string{
		nil,
		{},
		{"sh", "-c", "status"},
		{"bash", "-c", "skein agent"},
		{"skein", "agent"},
		{"status"},
		{"fleet", "start"},
		{"fleet", "start", "-n"},
		{"fleet", "init"},
		{"fleet", "remove", "acme"},
		{"agent", "stop", "hub"},
		{"agent", "start", "hub"},
		{"agent", "send", "hub", "hi"},
		{"agent", "hub"},
		{"prune"},
		{"hook", "claude", "Stop"},
		{"agent", "--apply"},
		{"agent", "--apply=true"},
		{"agent", "--", "--apply"},
		{"config", "set", "x"},
	} {
		c, err := Allowed(argv)
		if !errors.Is(err, ErrNotReadOnly) || !c.IsZero() {
			t.Errorf("%v: allowed (%v), want ErrNotReadOnly and no command", argv, err)
		}
	}
	argv := []string{"agent"}
	c, _ := Allowed(argv)
	argv[0] = "prune"
	got := c.Argv()
	got[0] = "stop"
	if c.Argv()[0] != "agent" {
		t.Errorf("the command changed after Allowed passed it: %v", c.Argv())
	}
	if !(ReadCommand{}).IsZero() {
		t.Error("the zero ReadCommand is a command")
	}
}
