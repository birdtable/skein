package command

import (
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/kernel/keyclass"
)

// block is the [runtime.command] table of a file, as TOML decodes it.
func block(t *testing.T, src string) map[string]any {
	t.Helper()
	var m struct {
		Runtime struct {
			Use     string         `toml:"use"`
			Command map[string]any `toml:"command"`
		} `toml:"runtime"`
	}
	if err := toml.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	if m.Runtime.Use != "command" {
		t.Fatalf("[runtime] use = %q", m.Runtime.Use)
	}
	return m.Runtime.Command
}

// A [runtime.command] table of argv, stream = "jsonl" and a map parses into
// the command, its stream and its map. An unknown key in it is a warning that
// names the nearest key, the table is still taken, and the exit stays 0: a
// misspelt key is never an error. A known key of the wrong type, a stream
// not read and a table with no argv are errors, an unknown key at or near a
// security-class key is one too, and no key of the table is in that class.
//
// What it costs when this fails: a project's own CLI is refused for a
// spelling, or one that misspells a key runs with the key ignored and no
// word of it, or the table quietly becomes a way past the roster's guards.
func TestConfig(t *testing.T) {
	t.Parallel()
	good := block(t, `
[runtime]
use = "command"

[runtime.command]
argv = ["tool", "--json"]
dir = "work"
stream = "jsonl"

[runtime.command.map]
msg = "assistant"
err = "failure"
`)
	c, errs, warns := Parse(good)
	if len(errs)+len(warns) != 0 {
		t.Fatalf("findings on a good table: %v %v", errs, warns)
	}
	if !slices.Equal(c.Argv, []string{"tool", "--json"}) || c.Dir != "work" || c.Stream != StreamJSONL || c.Map["msg"] != "assistant" || c.Map["err"] != "failure" || len(c.Map) != 2 {
		t.Errorf("read %+v", c)
	}

	typo := block(t, `
[runtime]
use = "command"

[runtime.command]
argv = ["tool"]
streem = "jsonl"
`)
	c, errs, warns = Parse(typo)
	if len(errs) != 0 || len(warns) != 1 || warns[0].Key != "streem" || !strings.Contains(warns[0].Expected, "Did you mean stream?") {
		t.Errorf("a misspelt key: errors %v, warnings %v", errs, warns)
	}
	if !slices.Equal(c.Argv, []string{"tool"}) || c.Stream != StreamJSONL {
		t.Errorf("the table was not taken past the warning: %+v", c)
	}
	if _, errs, warns := Parse(map[string]any{"argv": []any{"tool"}, "zzzzzz": 1}); len(errs) != 0 || len(warns) != 1 || strings.Contains(warns[0].Expected, "Did you mean") {
		t.Errorf("a key near none: errors %v, warnings %v", errs, warns)
	}

	for name, in := range map[string]map[string]any{
		"no argv":          {"stream": "jsonl"},
		"an empty argv":    {"argv": []any{}},
		"argv a string":    {"argv": "tool"},
		"an argv of ints":  {"argv": []any{"tool", int64(1)}},
		"dir a list":       {"argv": []any{"tool"}, "dir": []any{"x"}},
		"another stream":   {"argv": []any{"tool"}, "stream": "json"},
		"a map of ints":    {"argv": []any{"tool"}, "map": map[string]any{"msg": int64(1)}},
		"a near guard key": {"argv": []any{"tool"}, "denny": []any{"x"}},
		"a guard key":      {"argv": []any{"tool"}, "deny": []any{"x"}},
	} {
		if _, errs, _ := Parse(in); len(errs) == 0 {
			t.Errorf("%s: no error", name)
		}
	}

	for _, k := range Keys() {
		if slices.Contains(keyclass.Security(), k) {
			t.Errorf("%s is in the security class", k)
		}
	}
}
