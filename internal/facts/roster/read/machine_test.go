package read

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/tomllines"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// machine.toml is found in ${XDG_CONFIG_HOME:-~/.config}/skein: a variable
// that is not an absolute path reads as unset; no file is a Doc that says
// so and no error; and a syntax error is the text the walk gives for the same
// bytes, path:line and all, which rostertree.ParseMachine hands on as it is.
//
// What it costs when this fails: a person's machine.toml is read from the
// wrong folder, or not at all, with no word, or a syntax error loses the
// line that names it.
func TestMachine(t *testing.T) {
	t.Parallel()
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	for _, c := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"XDG_CONFIG_HOME first", map[string]string{"XDG_CONFIG_HOME": "/xdg"}, "/xdg/skein/machine.toml"},
		{"then ~/.config", nil, "/person/.config/skein/machine.toml"},
		{"a relative one reads as unset", map[string]string{"XDG_CONFIG_HOME": "rel/config"}, "/person/.config/skein/machine.toml"},
	} {
		got, err := MachinePath("linux", "/person", env(c.env))
		if err != nil || got != filepath.FromSlash(c.want) {
			t.Errorf("%s: %q %v, want %q", c.name, got, err, c.want)
		}
	}
	if _, err := MachinePath("linux", "relative/home", env(nil)); err == nil {
		t.Error("a home that is no absolute path names a folder")
	}

	home := isolate.TempDir(t)
	system, p := machineIn(t, home)
	d, err := Machine(system, home, env(nil))
	if err != nil || !d.Missing || d.Level != MachineLevel {
		t.Fatalf("no file: %+v %v, want Missing and no error", d, err)
	}

	write := func(src string) {
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("cap = 6\n[guards]\naccount = false\n")
	d, err = Machine(system, home, env(nil))
	if err != nil || d.Missing || d.Path != p {
		t.Fatalf("a file: %+v %v, want %s read", d, err, p)
	}
	if v, ok := d.Root.Get("cap"); !ok || v.Int != 6 || v.Line != 1 {
		t.Errorf("cap: %+v %v", v, ok)
	}

	for _, src := range []string{"cap = \n", "[guards\naccount = false\n", "cap = 1\ncap = 2\n"} {
		write(src)
		_, got := Machine(system, home, env(nil))
		_, want := tomllines.Doc(p, MachineLevel, []byte(src))
		if got == nil || want == nil || got.Error() != want.Error() {
			t.Errorf("%q: %v, want the walk's %v", src, got, want)
		}
	}
}

// machineIn is where machine.toml is for home, a folder on this machine, its
// own folder made, and the system whose rule takes such a folder for a home:
// a PC's is no absolute path by a Unix system's.
func machineIn(t *testing.T, home string) (system, path string) {
	t.Helper()
	unset := func(string) string { return "" }
	system = "linux"
	path, err := MachinePath(system, home, unset)
	if err != nil {
		system = "windows"
		path, err = MachinePath(system, home, unset)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	return system, path
}
