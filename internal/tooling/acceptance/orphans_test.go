package acceptance

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// twoInSuperset is the superset fleet with a second agent, spare, both
// started and spare parked: idle, its terminal closed, its workspace kept.
// It returns the roster and spare's workspace id with the fleet. Each of
// the six tests builds its own, in its own home, and runs beside the
// others under t.Parallel: they archive and remove, so no fleet is
// shared between them.
func twoInSuperset(t *testing.T) (string, map[string]string, func(args ...string) clitest.Result, func() string, string) {
	t.Helper()
	dir, env, run, ss, agents := supersetFleetIn(t)
	pushed(t, filepath.Join(agents, "spare"))
	if r := run("agent", "add", "spare", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster) //nolint:gosec // the test's own roster
	if err := os.WriteFile(roster, []byte(strings.Replace(string(b), "cap      = 1", "cap      = 2", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 2") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "pause", "spare", "--apply"); r.Code != 0 {
		t.Fatalf("park: exit %d:\n%s", r.Code, r.Out())
	}
	names, _ := filepath.Glob(filepath.Join(env["SKEIN_FAKE_SUPERSET_DIR"], "ws", "*", "name"))
	for _, n := range names {
		if b, _ := os.ReadFile(n); strings.TrimSpace(string(b)) == "tidy-spare" { //nolint:gosec // the test's own fake
			return roster, env, run, ss, filepath.Base(filepath.Dir(n))
		}
	}
	t.Fatalf("no workspace tidy-spare:\n%s", ss())
	return "", nil, nil, nil, ""
}

// sparedOut takes spare out of roster as a person does by hand, leaving
// its workspace behind.
func sparedOut(t *testing.T, roster string) {
	t.Helper()
	b, err := os.ReadFile(roster) //nolint:gosec // the test's own roster
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "spare") {
			kept = append(kept, line)
		}
	}
	if err := os.WriteFile(roster, []byte(strings.Join(kept, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Through the binary: remove names the removed agent's workspace in
// its plan and archives it with --apply, and archives no other.
//
// What it costs when this fails: every agent a person removes leaves its
// workspace in Superset's sidebar, as skein-view-builder's was left.
func TestRemoveArchivesTheRemovedAgentsWorkspace(t *testing.T) {
	t.Parallel()
	_, _, run, ss, spare := twoInSuperset(t)
	if r := run("agent", "remove", "spare", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "would archive    tidy-spare") || strings.Contains(ss(), "workspaces archive") {
		t.Fatalf("dry: exit %d:\n%s\n%s", r.Code, r.Out(), ss())
	}
	if r := run("agent", "remove", "spare", "--yes"); r.Code != 0 {
		t.Fatalf("apply: exit %d:\n%s", r.Code, r.Out())
	}
	c := ss()
	if strings.Count(c, "workspaces archive") != 1 || !strings.Contains(c, "workspaces archive "+spare+" --local --json") {
		t.Errorf("the archives:\n%s", c)
	}
	if r := run("doctor"); strings.Contains(r.Out(), "orphan") {
		t.Errorf("doctor after:\n%s", r.Out())
	}
}

// Through the binary: an agent a person takes out of skein.toml by
// hand leaves an orphan, which doctor names beside the roster's layout and
// its cost, setup names in its plan, and setup --apply archives.
//
// What it costs when this fails: a roster edited by hand leaves workspaces
// behind that nothing ever names or clears.
func TestSetupArchivesAnOrphanDoctorNames(t *testing.T) {
	t.Parallel()
	roster, _, run, ss, spare := twoInSuperset(t)
	sparedOut(t, roster)
	if r := run("doctor"); !strings.Contains(r.Out(), "orphan") || !strings.Contains(r.Out(), "tidy-spare") || !strings.Contains(r.Out(), "spare's superset workspace, not in the roster") ||
		!strings.Contains(r.Out(), "superset clone: builder-1") || !strings.Contains(r.Out(), "about 2 to 3 git launches a minute idle") {
		t.Fatalf("doctor: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "init", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "would archive    tidy-spare") || strings.Contains(ss(), "workspaces archive") {
		t.Fatalf("dry: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("apply: exit %d:\n%s", r.Code, r.Out())
	}
	if c := ss(); strings.Count(c, "workspaces archive") != 1 || !strings.Contains(c, "workspaces archive "+spare+" --local --json") {
		t.Errorf("the archives:\n%s", c)
	}
	if r := run("doctor"); strings.Contains(r.Out(), "tidy-spare") {
		t.Errorf("doctor after:\n%s", r.Out())
	}
}

// setup --apply whose read of Superset fails archives and moves
// nothing, and ends on a warning, failed, never "the machine is ready".
//
// What it costs when this fails: a scripted move reports success while
// nothing moved, and the fleet stays in its old layout unnoticed.
func TestSetupThatCannotReadSupersetIsNotReady(t *testing.T) {
	t.Parallel()
	_, env, run, ss, _ := twoInSuperset(t)
	env["SKEIN_FAKE_SUPERSET_FAIL"] = "workspaces list"
	r := run("fleet", "init", "--apply")
	if r.Code != ending.Code(ending.Failed) || strings.Contains(r.Out(), "the machine is ready") || !strings.Contains(r.Out(), "refused") ||
		!strings.Contains(r.Out(), "the workspaces skein made could not be read, so nothing was moved or archived") || strings.Contains(ss(), "workspaces archive") {
		t.Errorf("exit %d:\n%s", r.Code, r.Out())
	}
}

// A workspace with skein's tag that skein did not make is named as
// kept, in words that say what happens to it.
//
// What it costs when this fails: "no agent's workspace … is left" reads as
// though no workspace is left.
func TestSetupNamesAKeptWorkspaceAsKept(t *testing.T) {
	t.Parallel()
	_, env, run, _, _ := twoInSuperset(t)
	byHand := exec.Command(env["SKEIN_SUPERSET"], "workspaces", "create", "--local", "--project", "p", "--name", "tidy-stray", "--tag", "skein:tidy", "--checkout", "local", "--json") //nolint:gosec // the test's own fake
	byHand.Env = append(testkit.Clean(os.Environ()), "SKEIN_FAKE_SUPERSET_DIR="+env["SKEIN_FAKE_SUPERSET_DIR"])
	if out, err := byHand.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if r := run("fleet", "init", "--dry-run"); !strings.Contains(r.Out(), "kept tidy-stray: it carries skein's tag, but skein did not make it, so it is left for a person") {
		t.Errorf("exit %d:\n%s", r.Code, r.Out())
	}
}

// setup --apply whose archive of an orphan is refused ends refused,
// refused, never "the machine is ready".
//
// What it costs when this fails: a sweep that archived nothing reports
// success, and the orphan stays unnoticed.
func TestSetupWhoseArchiveFailsIsNotReady(t *testing.T) {
	t.Parallel()
	roster, env, run, _, _ := twoInSuperset(t)
	sparedOut(t, roster)
	env["SKEIN_FAKE_SUPERSET_FAIL"] = "workspaces archive"
	if r := run("fleet", "init", "--apply"); r.Code != ending.Code(ending.Refused) || strings.Contains(r.Out(), "the machine is ready") || !strings.Contains(r.Out(), "move or archive is left as it was") {
		t.Errorf("exit %d:\n%s", r.Code, r.Out())
	}
}

// Through the binary: doctor names a record skein keeps of a
// workspace its last listing did not hold, since when, and what becomes of
// it: the agent's next stop or start, or, once the agent is out of the
// roster, a person, with the record's file. (The launcher's own tests mark
// it from an empty listing.)
//
// What it costs when this fails: a record kept through a listing glitch is
// one nobody can see, so a workspace truly gone keeps it unnoticed.
func TestDoctorNamesAnUnseenRecord(t *testing.T) {
	t.Parallel()
	roster, env, run, _, _ := twoInSuperset(t)
	rec := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "superset", "spare.json")
	b, err := os.ReadFile(rec) //nolint:gosec // the test's own state
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]any
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	r["unseen"] = "2026-10-29T09:30:00Z"
	if b, err = json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rec, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("doctor"); !strings.Contains(r.Out(), "unseen") || !strings.Contains(r.Out(), "tidy-spare") ||
		!strings.Contains(r.Out(), "has not been in its list since 2026-10-29 09:30Z: skein keeps the record until spare's next stop or start finds it gone") {
		t.Errorf("doctor: exit %d:\n%s", r.Code, r.Out())
	}
	sparedOut(t, roster)
	if r := run("doctor"); !strings.Contains(r.Out(), "and spare is not in the roster, so nothing of skein's forgets the record: it is a person's to clear, "+rec) {
		t.Errorf("doctor, spare out of the roster: exit %d:\n%s", r.Code, r.Out())
	}
}
