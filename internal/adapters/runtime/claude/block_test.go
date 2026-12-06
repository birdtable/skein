package claude

import (
	"os"
	"reflect"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Claude's block holds exactly the five keys only Claude has, each with the
// value check the core's keys table makes today: a block of all five, each
// a value it takes, has no finding, and each wrong key or value is one,
// naming the key and what it expected, with the nearest key or word where
// one is close. "bypass" for permission_mode is told bypassPermissions, and
// allow, a key of the core's, is no key of Claude's block.
//
// What it costs when this fails: a misspelt permission mode passes and the
// agent starts in Claude's own default, or the block takes a key nobody
// reads, or a core key moves into Claude's block and other runtimes lose it.
func TestCheckBlock(t *testing.T) {
	t.Parallel()
	c := &Claude{}
	var names []string
	for _, k := range c.OwnedKeys() {
		names = append(names, k.Name)
	}
	if want := []string{"permission_mode", "cross_session_inbound", "remote_control", "chrome", "plugins"}; !reflect.DeepEqual(names, want) {
		t.Errorf("Claude's block holds %v, want exactly %v", names, want)
	}

	if f := c.CheckBlock(block(t, "testdata/block-ok.toml")); len(f) != 0 {
		t.Errorf("a block of the five keys, each a value Claude takes, has findings: %v", f)
	}
	got := c.CheckBlock(block(t, "testdata/block-bad.toml"))
	want := []spec.BlockFinding{
		{Key: "allow", Expected: "no such key; the block holds permission_mode, cross_session_inbound, remote_control, chrome, plugins"},
		{Key: "chrome", Expected: "a bool"},
		{Key: "cross_session_inbound", Expected: `"acept" is not one of accept, hold, refuse. Did you mean accept?`},
		{Key: "permission_mode", Expected: `"bypass" is not one of default, manual, acceptEdits, plan, dontAsk, auto, bypassPermissions. Did you mean bypassPermissions?`},
		{Key: "plugins", Expected: "a list of strings"},
		{Key: "remot_control", Expected: "no such key; the block holds permission_mode, cross_session_inbound, remote_control, chrome, plugins. Did you mean remote_control?"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the bad block:\n%v\nwant\n%v", got, want)
	}
}

// block is the TOML file at path as the core carries a runtime's block:
// decoded, unchecked.
func block(t *testing.T, path string) map[string]any {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := toml.Unmarshal(src, &m); err != nil {
		t.Fatal(err)
	}
	return m
}
