package programs

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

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
	var plate struct {
		Parts   []Part `json:"parts"`
		Drawing string `json:"drawing"`
		Linux   struct {
			Comment    string   `json:"comment"`
			Categories []string `json:"categories"`
		} `json:"linux"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&plate); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plate.Parts, All()) {
		t.Errorf("nameplate.json's parts are %+v, want %+v", plate.Parts, All())
	}
	if _, err := os.Stat(filepath.Join(packaging, filepath.FromSlash(plate.Drawing))); err != nil {
		t.Errorf("its drawing: %v", err)
	}
}
