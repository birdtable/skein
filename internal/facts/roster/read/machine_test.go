package read

import (
	"os"
	"strings"
	"testing"
)

// machine.toml's [guards] scratch_warn_bytes and scratch_warn_files are read
// with their lines, beside the account guard's keys, and default to G-491's
// 2 GiB and 200,000 files where the file leaves them out; a value below 1,
// or not a count, is refused with its line and the default stands; a
// misspelt key is named with its nearest.
//
// What it costs when this fails: doctor never reports a scratch folder, or
// reports every one, or a misspelt key leaves the operator's limit unread.
func TestMachineGuards(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("testdata/machine_guards.toml")
	if err != nil {
		t.Fatal(err)
	}
	g, finds, err := MachineGuardsOf("machine.toml", src)
	if err != nil || len(finds) != 0 {
		t.Fatalf("the fixture: %v %v", err, finds)
	}
	at := func(line int) Source { return Source{Level: "machine", File: "machine.toml", Line: line} }
	if want := (MachineGuards{ScratchWarnBytes: 1 << 30, ScratchWarnFiles: 50_000, BytesAt: at(6), FilesAt: at(7)}); g != want {
		t.Errorf("the fixture: %+v, want %+v", g, want)
	}

	defaults := MachineGuards{ScratchWarnBytes: 2147483648, ScratchWarnFiles: 200000}
	for _, src := range []string{"cap = 6\n", "[guards]\naccount = false\n"} {
		g, finds, err := MachineGuardsOf("machine.toml", []byte(src))
		if err != nil || len(finds) != 0 || g != defaults {
			t.Errorf("%q: %+v %v %v, want the defaults %+v", src, g, finds, err, defaults)
		}
	}

	for _, c := range []struct{ name, src, why string }{
		{"files below 1", "[guards]\nscratch_warn_files = 0\n", "guards.scratch_warn_files: 0 is no limit: a count, 1 or more"},
		{"bytes below 1", "[guards]\nscratch_warn_bytes = -5\n", "guards.scratch_warn_bytes: -5 is no limit"},
		{"a size in words", "[guards]\nscratch_warn_bytes = \"2G\"\n", "guards.scratch_warn_bytes: 2G is no limit"},
		{"a misspelt key", "[guards]\nscratch_warn_file = 9\n", "guards holds no key scratch_warn_file; its keys are account, account_reserve, scratch_warn_bytes, scratch_warn_files. Did you mean scratch_warn_files?"},
	} {
		g, finds, err := MachineGuardsOf("machine.toml", []byte(c.src))
		if err != nil || len(finds) != 1 || finds[0].At.Line != 2 || !strings.HasPrefix(finds[0].Text, c.why) {
			t.Errorf("%s: %+v %v, want one finding at line 2 starting %q", c.name, finds, err, c.why)
		}
		if g != defaults {
			t.Errorf("%s: %+v, want the defaults to stand", c.name, g)
		}
	}
}
