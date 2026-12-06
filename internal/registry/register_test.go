package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Register writes an entry once, leaves it for the same file, refuses a
// second project of one name whose file is still there, and lets a moved
// project take its name back once the old file is gone.
func TestRegisterIsTheRegistrysOneWriter(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	now := time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)
	a, b := filepath.Join(t.TempDir(), "skein.toml"), filepath.Join(t.TempDir(), "skein.toml")
	_ = os.WriteFile(a, nil, 0o600)
	_ = os.WriteFile(b, nil, 0o600)
	if wrote, err := Register(d, "acme", a, now); err != nil || !wrote {
		t.Fatalf("%v %v", wrote, err)
	}
	if wrote, err := Register(d, "tidy", b, now); err != nil || !wrote {
		t.Fatal(err)
	}
	if wrote, err := Register(d, "acme", a, now.Add(time.Hour)); err != nil || wrote {
		t.Errorf("again: %v %v", wrote, err)
	}
	if _, err := Register(d, "acme", b, now); err == nil || !strings.Contains(err.Error(), "registered already") {
		t.Errorf("a second acme: %v", err)
	}
	_ = os.Remove(a)
	if wrote, err := Register(d, "acme", b, now); err != nil || !wrote {
		t.Errorf("moved: %v %v", wrote, err)
	}
	e, ok, err := Lookup(d, "acme")
	if err != nil || !ok || filepath.Base(filepath.Dir(e.File)) != filepath.Base(filepath.Dir(b)) || !e.Registered.Equal(now) {
		t.Errorf("%+v %v %v", e, ok, err)
	}
	if es, _ := Read(d); len(es) != 2 {
		t.Errorf("%+v", es)
	}
}

// RegisterIn writes under the folder it is given and under no other: the
// state folder of the Dirs beside it stays empty, and Register is
// RegisterIn at Dirs.State.
//
// What it costs when this fails: a caller that hands a state folder writes
// the machine's registry, or a test needs t.Setenv and cannot run in parallel.
func TestRegisterInWritesUnderTheFolderItIsGiven(t *testing.T) {
	ours, theirs := t.TempDir(), t.TempDir()
	d := paths.Dirs{State: theirs}
	file := filepath.Join(t.TempDir(), "skein.toml")
	_ = os.WriteFile(file, nil, 0o600)
	now := time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)
	if wrote, err := RegisterIn(ours, "acme", file, now); err != nil || !wrote {
		t.Fatalf("%v %v", wrote, err)
	}
	if es, err := ReadFile(filepath.Join(ours, FileName)); err != nil || len(es) != 1 || es[0].Name != "acme" {
		t.Errorf("the folder it was given: %+v %v", es, err)
	}
	if es, err := Read(d); err != nil || len(es) != 0 {
		t.Errorf("the process's own folder was written: %+v %v", es, err)
	}
	if wrote, err := Register(d, "acme", file, now); err != nil || !wrote {
		t.Fatalf("Register: %v %v", wrote, err)
	}
	if es, err := Read(d); err != nil || len(es) != 1 {
		t.Errorf("Register is RegisterIn at Dirs.State: %+v %v", es, err)
	}
}

// #185. Forget drops one entry and leaves the rest and its roster alone.
//
// What it costs when this fails: forgetting a dead project drops a live one,
// or reports it forgot something that was never there.
func TestForgetDropsOneProjectAndNothingElse(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	dir := t.TempDir()
	for _, n := range []string{"acme", "box"} {
		if _, err := Register(d, n, filepath.Join(dir, n+".toml"), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if gone, err := Forget(d, "ghost"); err != nil || gone {
		t.Errorf("a project that is not there: %v %v", gone, err)
	}
	if gone, err := Forget(d, "acme"); err != nil || !gone {
		t.Fatalf("acme: %v %v", gone, err)
	}
	es, err := Read(d)
	if err != nil || len(es) != 1 || es[0].Name != "box" {
		t.Errorf("left %+v, %v", es, err)
	}
}

// The machine scope's name is no project's (#1370): registering a project called _machine is
// refused, saying the folder is the machine scope's spool, and nothing is written; an ordinary
// name in the same state folder registers.
//
// What it costs when this fails: a project called _machine is registered, and its spool and
// the machine's share <state>/_machine.
func TestTheMachineScopesNameIsNoProjects(t *testing.T) {
	state := t.TempDir()
	file := filepath.Join(t.TempDir(), "skein.toml")
	if err := os.WriteFile(file, []byte("project = \"acme\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		refused bool
	}{
		{Reserved, true},
		{"acme", false},
	} {
		wrote, err := RegisterIn(state, c.name, file, time.Now())
		switch {
		case c.refused && (err == nil || wrote || !strings.Contains(err.Error(), "machine scope")):
			t.Errorf("registering %q: wrote %v, %v; want refused, naming the machine scope", c.name, wrote, err)
		case !c.refused && (err != nil || !wrote):
			t.Errorf("registering %q: wrote %v, %v", c.name, wrote, err)
		}
	}
	entries, err := ReadFile(filepath.Join(state, FileName))
	if err != nil || len(entries) != 1 || entries[0].Name != "acme" {
		t.Errorf("the registry holds %v (%v), want acme alone", entries, err)
	}
}
