package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Through the binary: a 3-agent roster in clone, builder running and
// e2e and hub parked, moves to session with one config line and one
// command. setup names each move first; --apply archives the idle two's
// clone workspaces at once and leaves builder's; their starts make session
// workspaces, and builder's next start archives its clone one and makes its
// session one.
//
// What it costs when this fails: moving a fleet to the layout that costs
// Superset's host no git means making and archiving its workspaces by
// hand, or a move archives the workspace of an agent that runs.
func TestAFleetMovesFromCloneToSessionInOneStep(t *testing.T) {
	t.Parallel()
	dir, env, run, ss, agents := supersetFleetIn(t)
	for _, a := range []string{"e2e", "hub"} {
		pushed(t, filepath.Join(agents, a))
		if r := run("agent", "add", a, "--kind", "builder", "--apply"); r.Code != 0 {
			t.Fatalf("add %s: exit %d:\n%s", a, r.Code, r.Out())
		}
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster) //nolint:gosec // the test's own roster
	if err := os.WriteFile(roster, []byte(strings.Replace(string(b), "cap      = 1", "cap      = 3", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "3 started") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	for _, a := range []string{"e2e", "hub"} {
		if r := run("agent", "pause", a, "--apply"); r.Code != 0 {
			t.Fatalf("park %s: exit %d:\n%s", a, r.Code, r.Out())
		}
	}
	old := workspaceIDs(t, env)
	b, _ = os.ReadFile(roster) //nolint:gosec // the test's own roster
	if err := os.WriteFile(roster, append(b, "\n[superset]\nworkspaces = \"session\"\n"...), 0o600); err != nil {
		t.Fatal(err)
	}

	r := run("fleet", "init", "--dry-run")
	out := r.Out()
	if r.Code != 0 || !strings.Contains(out, "would move       e2e  clone → session: its clone workspace tidy-e2e is archived, and its next start makes the session one") ||
		!strings.Contains(out, "would move       hub  clone → session") || !strings.Contains(out, "move builder-1  clone → session at its next start: a terminal still runs in it, as Superset's terminal list says") ||
		strings.Contains(ss(), "workspaces archive") {
		t.Fatalf("setup's plan: exit %d:\n%s", r.Code, out)
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup --apply: exit %d:\n%s", r.Code, r.Out())
	}
	c := ss()
	if strings.Count(c, "workspaces archive") != 2 || !strings.Contains(c, "workspaces archive "+old["tidy-e2e"]) ||
		!strings.Contains(c, "workspaces archive "+old["tidy-hub"]) || strings.Contains(c, "workspaces archive "+old["tidy-builder-1"]) {
		t.Fatalf("setup --apply's archives:\n%s", c)
	}

	for _, a := range []string{"e2e", "hub"} {
		if r := run("agent", "start", a, "--apply"); r.Code != 0 {
			t.Fatalf("start %s after the move: exit %d:\n%s", a, r.Code, r.Out())
		}
	}
	if n := strings.Count(ss(), "workspaces create --local --session"); n != 2 {
		t.Errorf("%d session workspaces made, want 2:\n%s", n, ss())
	}
	if r := run("agent", "pause", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("park builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("builder-1's next start: exit %d:\n%s", r.Code, r.Out())
	}
	c = ss()
	if !strings.Contains(c, "workspaces archive "+old["tidy-builder-1"]) || strings.Count(c, "workspaces create --local --session") != 3 {
		t.Errorf("builder-1's move at its next start:\n%s", c)
	}
	if r := run("fleet", "init", "--dry-run"); strings.Contains(r.Out(), "move ") {
		t.Errorf("a move is left after the fleet moved:\n%s", r.Out())
	}
}

// workspaceIDs is the fake's workspaces by name.
func workspaceIDs(t *testing.T, env map[string]string) map[string]string {
	t.Helper()
	ids := map[string]string{}
	names, _ := filepath.Glob(filepath.Join(env["SKEIN_FAKE_SUPERSET_DIR"], "ws", "*", "name"))
	for _, n := range names {
		b, _ := os.ReadFile(n) //nolint:gosec // the test's own fake
		ids[strings.TrimSpace(string(b))] = filepath.Base(filepath.Dir(n))
	}
	return ids
}
