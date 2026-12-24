package initfleet

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A copy is another fleet's setup under the new one's name: its kinds byte for
// byte, its agents renamed, this folder's repo, and what it leaves out said in
// the plan. A copied trust_folders = false is said, in the plan and once it is made. The fleet copied stays as it was, and a kind's file that is in the
// folder already is never written over.
//
// What it costs when this fails: a fleet copied from another changes it, or
// writes over a person's own kinds.
func TestTheMakerCopiesAnotherFleetsSetup(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	put := func(at, body string) {
		t.Helper()
		at = filepath.Join(home, at)
		if err := os.MkdirAll(filepath.Dir(at), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(at string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(home, at))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	was := "fleet = \"acme\"\nskein = \"0.6\"\nlauncher = \"tmux\"\ncap = 2\nhome = \"~/acme-home\"\n\n[agents]\nweb = { kind = \"builder\", repo = \"acme/shop\" }\ntill = { kind = \"builder\", repo = \"acme/shop\" }\n"
	put("acme/skein.toml", was)
	put("acme/kinds/builder.md", "# Builder\n")
	for _, d := range []string{"tidy", "docs/kinds"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	m := Maker{Home: home,
		RepoAt:   func(context.Context, string) Repo { return Repo{Is: spec.Yes, Origin: "me/till"} },
		RosterOf: func(name string) (string, error) { return filepath.Join(home, name, "skein.toml"), nil }}
	a := Ask{Dir: "~/tidy", Setup: 2, From: "acme"}
	lines, err := m.Plan(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	said := ""
	for _, l := range lines {
		said += l.Name + ": " + l.What + "\n"
	}
	for _, want := range []string{"skein.toml: at the folder's top: 2 agents, as acme has them\n", "kinds/: 1 file, as acme has it\n", "left out: acme's own home\n"} {
		if !strings.Contains(said, want) {
			t.Errorf("the plan lacks %q:\n%s", want, said)
		}
	}
	if _, err := m.Apply(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	got := read("tidy/skein.toml")
	for _, want := range []string{`fleet = "tidy"`, `builder-1 = { kind = "builder", repo = "me/till" }`, `builder-2 = { kind = "builder", repo = "me/till" }`} {
		if !strings.Contains(got, want) {
			t.Errorf("the copy lacks %s:\n%s", want, got)
		}
	}
	if read("tidy/kinds/builder.md") != "# Builder\n" || read("acme/skein.toml") != was {
		t.Error("the kind is not acme's, or acme's own roster changed")
	}
	put("docs/kinds/builder.md", "mine")
	a.Dir = "~/docs"
	if _, err := m.Apply(t.Context(), a); err == nil || !strings.Contains(err.Error(), "kinds/builder.md is there already") || read("docs/kinds/builder.md") != "mine" {
		t.Errorf("a folder with a kind of its own ends %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "docs", "skein.toml")); err == nil {
		t.Error("a refused copy left a skein.toml")
	}
	put("shy/skein.toml", "trust_folders = false\n"+was)
	a = Ask{Dir: "~/tidy2", Setup: 2, From: "shy"}
	if err := os.MkdirAll(filepath.Join(home, "tidy2"), 0o750); err != nil {
		t.Fatal(err)
	}
	if lines, err := m.Plan(t.Context(), a); err != nil || !slices.Contains(lines, Line{"Claude's trust", "not written: trust_folders is off, so Claude asks you"}) {
		t.Errorf("a setup with trust_folders off is planned as %q, %v", lines, err)
	}
	if made, err := m.Apply(t.Context(), a); err != nil || !made.AsksTrust {
		t.Errorf("a setup with trust_folders off is made as %+v, %v", made, err)
	}
	a = Ask{Dir: "~/tidy3", Setup: 2, From: "gone"}
	if err := os.Mkdir(filepath.Join(home, "tidy3"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Plan(t.Context(), a); err == nil || !strings.Contains(err.Error(), "gone's setup can't be copied") {
		t.Errorf("a fleet that is gone ends %v", err)
	}
}
