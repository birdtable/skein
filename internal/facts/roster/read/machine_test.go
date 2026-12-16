package read

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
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

// machine.toml is found in ${XDG_CONFIG_HOME:-~/.config}/skein: a variable
// that is not an absolute path reads as unset; no file is a Doc that says
// so and no error; and a syntax error is the text machine.ParseConfig gives
// for the same bytes, path:line and all.
//
// What it costs when this fails: a person's machine.toml is read from the
// wrong folder, or not at all, with no word, or a syntax error loses the
// line that names it.
func TestMachine(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	xdg := isolate.TempDir(t)
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	write := func(dir, src string) string {
		p := filepath.Join(dir, "skein", "machine.toml")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	for _, c := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"XDG_CONFIG_HOME first", map[string]string{"XDG_CONFIG_HOME": xdg}, filepath.Join(xdg, "skein", "machine.toml")},
		{"then ~/.config", nil, filepath.Join(home, ".config", "skein", "machine.toml")},
		{"a relative one reads as unset", map[string]string{"XDG_CONFIG_HOME": "rel/config"}, filepath.Join(home, ".config", "skein", "machine.toml")},
	} {
		got, err := MachinePath("linux", home, env(c.env))
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, err, c.want)
		}
	}
	if _, err := MachinePath("linux", "relative/home", env(nil)); err == nil {
		t.Error("a home that is no absolute path names a folder")
	}

	d, err := Machine("linux", home, env(map[string]string{"XDG_CONFIG_HOME": xdg}))
	if err != nil || !d.Missing || d.Level != MachineLevel {
		t.Fatalf("no file: %+v %v, want Missing and no error", d, err)
	}

	p := write(xdg, "cap = 6\n[guards]\naccount = false\n")
	d, err = Machine("linux", home, env(map[string]string{"XDG_CONFIG_HOME": xdg}))
	if err != nil || d.Missing || d.Path != p {
		t.Fatalf("a file: %+v %v, want %s read", d, err, p)
	}
	if v, ok := d.Root.Get("cap"); !ok || v.Int != 6 || v.Line != 1 {
		t.Errorf("cap: %+v %v", v, ok)
	}

	for _, src := range []string{"cap = \n", "[guards\naccount = false\n", "cap = 1\ncap = 2\n"} {
		p := write(xdg, src)
		_, got := Machine("linux", home, env(map[string]string{"XDG_CONFIG_HOME": xdg}))
		_, want := machine.ParseConfig(p, []byte(src))
		if got == nil || want == nil || got.Error() != want.Error() {
			t.Errorf("%q: %v, want today's %v", src, got, want)
		}
	}
}
