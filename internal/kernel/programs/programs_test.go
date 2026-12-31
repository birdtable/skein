package programs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// filled is a folder that holds files called names, each with what this
// system adds to a program's.
func filled(t *testing.T, dir string, names ...string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, proc.LocalFileName(n)), []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Each program finds the two others by the names its own folder uses.
//
// What it costs when this fails: an Engine starts no worker, or a command
// says the Engine's program is missing where a release put it.
func TestEachProgramFindsTheOthersInItsFolder(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	plain := filled(t, filepath.Join(root, "bin"), "skein", "skein-engine", "skein-database")
	app := filled(t, filepath.Join(root, "skein-app", "Skein.app", "Contents", "Programs"), "Skein", "Skein Engine", "Skein Database")
	for _, from := range All() {
		for _, to := range All() {
			at := func(dir, name string) string { return filepath.Join(dir, proc.LocalFileName(name)) }
			if got, want := Beside(at(plain, string(from)), to), at(plain, string(to)); got != want {
				t.Errorf("beside %s, %s is %s, want %s", from, to, got, want)
			}
			if got, want := Beside(at(app, from.Shown()), to), at(app, to.Shown()); got != want {
				t.Errorf("beside %s, %s is %s, want %s", from.Shown(), to, got, want)
			}
		}
	}
}

// A link beside the app, which an upgrade puts where the old program was,
// leads to the programs in the app, never to the other links.
//
// What it costs when this fails: a login item from before the app starts an
// Engine whose workers run no skein.
func TestALinkToAProgramLeadsToItsApp(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	app := filled(t, filepath.Join(root, "skein-app", "Skein.app", "Contents", "Programs"), "Skein", "Skein Engine", "Skein Database")
	link := filepath.Join(root, "skein-engine")
	if err := os.Symlink(filepath.Join("skein-app", "Skein.app", "Contents", "Programs", proc.LocalFileName("Skein Engine")), link); err != nil {
		t.Fatal(err)
	}
	skein := filepath.Join(app, proc.LocalFileName("Skein"))
	if got := Typed(skein, Skein); got != skein {
		t.Errorf("with no link to skein beside the app it is typed as %s", got)
	}
	typed := filepath.Join(root, proc.LocalFileName("skein"))
	if err := os.Symlink(skein, typed); err != nil {
		t.Fatal(err)
	}
	if got := Typed(skein, Skein); got != typed {
		t.Errorf("skein is typed as %s, want the link %s", got, typed)
	}
	for _, p := range []string{typed, skein} {
		if got := Real(p); got != skein {
			t.Errorf("%s is really %s, want %s", p, got, skein)
		}
	}
	other := filepath.Join(app, proc.LocalFileName("skein")) // as a PATH that names the app's folder finds it
	if _, err := os.Stat(other); err == nil && Real(other) != skein {
		t.Errorf("%s is really %s, want %s", other, Real(other), skein)
	}
	if got, want := Beside(link, Skein), filepath.Join(app, proc.LocalFileName("Skein")); got != want {
		t.Errorf("beside the link: %s, want %s", got, want)
	}
}

// What it costs when this fails: an Engine started from the app is not
// known for the Engine, so the database takes no write from it.
func TestAProgramIsKnownByEitherName(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		path, program string
		want          bool
	}{
		{"skein-engine", "skein-engine", true},
		{filepath.Join("a folder", "Skein Engine"), "skein-engine", true},
		{"Skein Database", "skein-engine", false},
		{"skein", "skein-engine", false},
		{"Claude", "claude", true},
		{"skein", "claude", false},
	} {
		if got := Named(c.path, c.program); got != c.want {
			t.Errorf("%s is %s: %t, want %t", c.path, c.program, got, c.want)
		}
	}
}

// The folder a release was unpacked in is read off a program's path, in an
// app or out of one, whether the program is there or gone.
//
// What it costs when this fails: a login item left by another release in the
// same folder is taken for some other skein's, and goes on starting it.
func TestTheFolderAReleaseIsIn(t *testing.T) {
	t.Parallel()
	bin := filepath.Join("box", "bin")
	for _, path := range []string{
		filepath.Join(bin, "skein-engine"),
		filepath.Join(bin, "skein-app", "Skein.app", "Contents", "Programs", "Skein Engine"),
	} {
		if got := Folder(path); got != bin {
			t.Errorf("%s is in %s, want %s", path, got, bin)
		}
	}
}
