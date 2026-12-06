package acceptance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// #2504 (G-526), through the binary: doctor lists the folders skein made
// with the roster that owns each, and marks an orphan: an agent's folder the
// roster does not name, said with why, in the JSON and in the human form.
//
// What it costs when this fails: before a cleanup nothing says whose a
// folder is, and a person works it out from what is inside it.
func TestDoctorListsEachFolderWithItsOwnerAndMarksAnOrphan(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	if _, err := registry.RegisterIn(stateOf(env), "tidy", roster, time.Now()); err != nil {
		t.Fatal(err)
	}
	if r, err := filepath.EvalSymlinks(roster); err == nil {
		roster = r // as the registry holds it, its links followed (registry.Register): a Mac's /tmp reads as /private/tmp
	}
	for _, agent := range []string{"builder", "old-one"} {
		if err := os.MkdirAll(filepath.Join(stateOf(env), "tidy", "agents", agent), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var report struct {
		Dirs []struct {
			Path, Where, Project, Agent, Roster, Why string
			Orphan                                   bool
		}
	}
	r := run("doctor", "--json")
	if err := json.Unmarshal([]byte(r.Stdout), &report); err != nil {
		t.Fatalf("doctor --json: exit %d, %v:\n%s", r.Code, err, r.Out())
	}
	held := map[string]string{}
	for _, f := range report.Dirs {
		held[f.Project+"/"+f.Agent] = f.Roster
		if f.Orphan {
			held[f.Project+"/"+f.Agent] += " orphan: " + f.Why
		}
	}
	builder, old := held["tidy/builder"], held["tidy/old-one"]
	if held["tidy/"] == "" || builder != roster || !strings.HasSuffix(old, " orphan: the roster at "+roster+" names no agent old-one") {
		t.Errorf("the folders' owners: project %q, builder %q, old-one %q, in %+v", held["tidy/"], builder, old, report.Dirs)
	}
	human := run("doctor")
	if out := human.Out(); !strings.Contains(out, "owned by "+roster) || !strings.Contains(out, "folder no roster owns: ") || !strings.Contains(out, "names no agent old-one") {
		t.Errorf("doctor does not say the owner or the orphan:\n%s", out)
	}
}

// #2505 (G-526), through the binary: a copy of a registered roster, checked
// out in another folder with the project's name, claims the registered
// roster's folder in skein's state. doctor run from the copy warns, naming
// both rosters and the fix, and remove from the copy takes its agent out of
// the copy and deletes nothing of that folder, naming the roster it is.
//
// What it costs when this fails: a second checkout of a roster removes an
// agent and deletes the folder of the registered roster's agent of that
// name.
func TestATwiceClaimedFolderIsWarnedOfAndRemoveKeepsIt(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("add", "scout", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	theirs := filepath.Join(dir, "skein.toml")
	if _, err := registry.RegisterIn(stateOf(env), "tidy", theirs, time.Now()); err != nil {
		t.Fatal(err)
	}
	if r, err := filepath.EvalSymlinks(theirs); err == nil {
		theirs = r // as the registry holds it, its links followed (registry.Register)
	}
	copied := filepath.Join(isolate.TempDir(t), "copy")
	if err := os.CopyFS(copied, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	ours := filepath.Join(copied, "skein.toml")
	scout := filepath.Join(stateOf(env), "tidy", "agents", "scout")
	if err := os.MkdirAll(filepath.Join(scout, "scratch"), 0o700); err != nil {
		t.Fatal(err)
	}
	fromCopy := func(args ...string) clitest.Result {
		t.Helper()
		return clitest.RunIn(t, copied, env, args...)
	}
	if out := fromCopy("doctor").Out(); !strings.Contains(out, "is claimed by 2 rosters, "+theirs+" and "+ours) || !strings.Contains(out, "give each of them a project name of its own") {
		t.Errorf("doctor from the copy does not warn of the folder both claim:\n%s", out)
	}
	r := fromCopy("remove", "scout", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "tidy's folder is the roster at "+theirs+"'s") {
		t.Errorf("remove from the copy: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(scout); err != nil {
		t.Errorf("remove from the copy deleted the registered roster's scout folder: %v", err)
	}
	if roster, _ := os.ReadFile(ours); strings.Contains(string(roster), "scout") {
		t.Errorf("scout is still in the copy:\n%s", roster)
	}
}
