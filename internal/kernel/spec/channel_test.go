package spec

import (
	"errors"
	"slices"
	"testing"
)

// A RemoteChannel runs only what Allowed passes: skein's read-only commands, and
// never one that writes, an --apply, a shell or another program.
//
// What it costs when this fails: the controller's pull over ssh becomes a
// way to run anything on a remote, a write included, through
// a port that promises a read.
func TestChannelAllowed(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{
		{"status"},
		{"ps", "--json"},
		{"plan", "--file", "skein.toml"},
		{"check"},
		{"doctor"},
		{"usage"},
		{"version"},
		{"proven", "abc123"},
		{"config", "show", "hub"},
		{"config", "diff", "hub"},
		{"projects", "list"},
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
		{"bash", "-c", "skein status"},
		{"skein", "status"},
		{"up"},
		{"stop", "hub"},
		{"start", "hub"},
		{"send", "hub", "hi"},
		{"prune"},
		{"view"},
		{"hook", "claude", "Stop"},
		{"plan", "--apply"},
		{"status", "--apply=true"},
		{"status", "--", "--apply"},
		{"config"},
		{"config", "set", "x"},
		{"projects"},
		{"projects", "add", "/w/acme"},
		{"projects", "forget", "acme"},
	} {
		c, err := Allowed(argv)
		if !errors.Is(err, ErrNotReadOnly) || !c.IsZero() {
			t.Errorf("%v: allowed (%v), want ErrNotReadOnly and no command", argv, err)
		}
	}
	argv := []string{"status"}
	c, _ := Allowed(argv)
	argv[0] = "up"
	got := c.Argv()
	got[0] = "stop"
	if c.Argv()[0] != "status" {
		t.Errorf("the command changed after Allowed passed it: %v", c.Argv())
	}
	if !(ReadCommand{}).IsZero() {
		t.Error("the zero ReadCommand is a command")
	}
}
