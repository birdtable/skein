package programs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/go-nameplate"
	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// app is a folder as a macOS archive leaves it: Skein.app in skein-app, each
// program but skein in a bundle of its own in it, under the name a person is
// shown, and a link to each by its typed name.
func app(t *testing.T) string {
	t.Helper()
	dir := isolate.TempDir(t)
	for _, p := range All() {
		file := isolate.InApp(t, p.Name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o750),
			os.WriteFile(filepath.Join(dir, file), []byte(p.Name), 0o600), os.Symlink(file, filepath.Join(dir, p.Name))); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// In the app each program finds the others, from its link and from its own
// file, and is typed by its link.
//
// What it costs when this fails: on a Mac an Engine finds no skein and no
// skein-database, or an agent's hooks are written with a path inside the app,
// which an older release does not have.
func TestInAnAppEachProgramFindsTheOthersAndItsLink(t *testing.T) {
	t.Parallel()
	dir := app(t)
	for _, from := range All() {
		link := filepath.Join(dir, from.Name)
		file, err := filepath.EvalSymlinks(link)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{link, file} {
			if got := Typed(path, from); got != link {
				t.Errorf("%s is typed as %s, want %s", path, got, link)
			}
			if !SameRelease(path, link, from) || SameRelease(path, filepath.Join(release(t), proc.LocalFileName(from.Name)), from) {
				t.Errorf("%s is not told from another release's", path)
			}
			for _, to := range All() {
				if b, err := os.ReadFile(Beside(path, to)); err != nil || string(b) != to.Name {
					t.Errorf("beside %s, %s is %q (%v)", path, to.Name, b, err)
				}
			}
		}
	}
}

// release is a folder with a file for each of skein's programs, by its typed
// name.
func release(t *testing.T) string {
	t.Helper()
	dir := isolate.TempDir(t)
	for _, p := range All() {
		if err := os.WriteFile(filepath.Join(dir, proc.LocalFileName(p.Name)), []byte(p.Name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// What it costs when this fails: an Engine finds no skein to run, or a
// command says the Engine's program is missing where a release put it.
func TestEachProgramFindsTheOthersOfItsRelease(t *testing.T) {
	t.Parallel()
	dir := release(t)
	for _, from := range All() {
		for _, to := range All() {
			want := filepath.Join(dir, proc.LocalFileName(to.Name))
			if got := Beside(filepath.Join(dir, proc.LocalFileName(from.Name)), to); got != want {
				t.Errorf("beside %s, %s is %s, want %s", from.Name, to.Name, got, want)
			}
		}
	}
}

// What it costs when this fails: a link in a PATH folder leads to whatever
// else is in that folder, and not to the release it is a link to.
func TestALinkLeadsToItsRelease(t *testing.T) {
	t.Parallel()
	dir := release(t)
	link := filepath.Join(isolate.TempDir(t), "hook")
	if err := os.Symlink(filepath.Join(dir, proc.LocalFileName(Engine().Name)), link); err != nil {
		t.Fatal(err)
	}
	if got, want := Beside(link, Skein()), filepath.Join(dir, proc.LocalFileName(Skein().Name)); got != want {
		t.Errorf("beside the link: %s, want %s", got, want)
	}
}

// What it costs when this fails: a command that finds no Engine can't say
// where it looked.
func TestAMissingProgramIsNamedWhereItBelongs(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	from := filepath.Join(dir, proc.LocalFileName(Skein().Name))
	if got, want := Beside(from, Engine()), filepath.Join(dir, proc.LocalFileName(Engine().Name)); got != want {
		t.Errorf("a missing Engine is looked for at %s, want %s", got, want)
	}
	if _, err := Engine().Beside(from); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing part: %v, want fs.ErrNotExist", err)
	}
}

// A build under a name of its own beside an installed skein is typed by its
// own path.
//
// What it costs when this fails: a candidate writes the installed skein into
// the hooks of the agents it starts.
func TestACandidateIsNotTypedAsTheInstalledSkein(t *testing.T) {
	t.Parallel()
	dir := release(t)
	installed, candidate := filepath.Join(dir, proc.LocalFileName(Skein().Name)), filepath.Join(dir, "skein-v1.2")
	if err := os.WriteFile(candidate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{installed, candidate} {
		if got := Typed(path, Skein()); got != path {
			t.Errorf("%s is typed as %s", path, got)
		}
	}
}

// The small hook program is used only where it runs and would hand what it
// can't answer to the very skein that names it.
//
// What it costs when this fails: a candidate's agents run the installed
// release's hooks, or an install of skein alone names a program that is not
// there, and every plain hook of its agents is lost.
func TestTheHookProgramIsTheOneOfTheSameSkein(t *testing.T) {
	t.Parallel()
	dir := release(t)
	skein, hook := filepath.Join(dir, proc.LocalFileName(Skein().Name)), filepath.Join(dir, proc.LocalFileName(Hook().Name))
	runs := func(path string) bool { _, err := os.Stat(path); return err == nil }
	if got := HookOf(skein, runs); got != hook {
		t.Errorf("a release's: %q, want %q", got, hook)
	}
	candidate := filepath.Join(dir, "skein-v1.2")
	if err := os.WriteFile(candidate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := HookOf(candidate, runs); got != "" {
		t.Errorf("a candidate's: %q, want none", got)
	}
	if got := HookOf(skein, nil); got != "" {
		t.Errorf("with nothing to say it runs: %q, want none", got)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if got := HookOf(skein, runs); got != "" {
		t.Errorf("a skein alone: %q, want none", got)
	}
	inApp := app(t)
	if got, want := HookOf(filepath.Join(inApp, Skein().Name), runs), filepath.Join(inApp, Hook().Name); got != want {
		t.Errorf("an app's: %q, want its link %q", got, want)
	}
}

// What it costs when this fails: an Engine that runs under the name a person
// is shown is not known for the Engine, and the database takes no write
// from it.
func TestAProgramIsKnownByEitherName(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"skein": "skein", "Skein": "skein", "skein-engine": "skein-engine",
		filepath.Join("a folder", "Skein Engine"): "skein-engine",
		filepath.Join("b", "Skein Database"):      "skein-database",
		"claude":                                  "claude", "skein-hook": "skein-hook",
	} {
		if got := Plain(path); got != want {
			t.Errorf("%s is %s, want %s", path, got, want)
		}
	}
}

// What it costs when this fails: a release is packed under other names than
// the programs look for.
func TestTheReleaseIsPackedUnderTheseNames(t *testing.T) {
	t.Parallel()
	packaging := filepath.Join("..", "..", "..", "packaging")
	b, err := os.ReadFile(filepath.Join(packaging, "nameplate.json"))
	if err != nil {
		t.Fatal(err)
	}
	plate, err := nameplate.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plate.Parts, All()) {
		t.Errorf("nameplate.json's parts are %+v, want %+v", plate.Parts, All())
	}
	if _, err := os.Stat(filepath.Join(packaging, filepath.FromSlash(plate.Drawing))); err != nil {
		t.Errorf("its drawing: %v", err)
	}
}
