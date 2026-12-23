package acceptance

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// wokenByBuilt is whether an agent's woken_by is read and send refuses a wake
// from an agent it does not list. Once skein reads the key and send refuses
// such a wake as refused, this turns true; the second half of TestWokenBy
// then holds it. Until then the roster's woken_by is no key skein knows.
const wokenByBuilt = true

// wokenRoster is testdata/woken-by's roster, with reviewer's woken_by left
// in, or taken out for what runs before the key is read.
func wokenRoster(t *testing.T, withKey bool) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "woken-by", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if withKey {
		return string(b)
	}
	out := strings.Replace(string(b), `, woken_by = ["lead"]`, "", 1)
	if out == string(b) {
		t.Fatalf("testdata/woken-by sets no woken_by:\n%s", b)
	}
	return out
}

// wokenMachine is a tidy fleet on roster, its three agents' folders pushed
// clones, and a run that sends as the agent named, or as a person for "".
func wokenMachine(t *testing.T, roster string) (map[string]string, func(as string, args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if err := os.WriteFile(filepath.Join(dir, "skein.toml"), []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"lead", "builder-1", "reviewer"} {
		pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", a))
	}
	as := func(who string, args ...string) clitest.Result {
		t.Helper()
		e := maps.Clone(env)
		if who != "" {
			e["SKEIN_PROJECT"], e["SKEIN_AGENT"] = "tidy", who
		}
		return clitest.RunIn(t, dir, e, args...)
	}
	return env, as
}

// An on-demand reviewer is woken by its lead alone. A send to it from
// an agent its woken_by does not list is refused, naming who
// may, and starts nothing, --apply or not; a send from a listed agent and
// from a person passes. A message outside the chain is still only warned:
// woken_by is about waking, not talking.
//
// What it costs when this fails: any agent on the roster wakes the reviewer,
// a session's cost and an account's share spent on a review its orchestrator
// never asked for; or a refusal names nobody, and the sender cannot tell
// whom to ask.
func TestWokenBy(t *testing.T) {
	t.Parallel()
	t.Run("a listed agent and a person wake it", func(t *testing.T) {
		t.Parallel()
		_, as := wokenMachine(t, wokenRoster(t, false))
		for _, who := range []string{"lead", ""} {
			if r := as(who, "agent", "send", "reviewer", "review PR 41", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "would post to reviewer's inbox") {
				t.Errorf("a dry send from %q: exit %d:\n%s", who, r.Code, r.Out())
			}
		}
	})
	t.Run("an agent woken_by does not list is refused", func(t *testing.T) {
		t.Parallel()
		if !wokenByBuilt {
			// skein does not read woken_by or refuse the wake.
			t.Skip("send does not refuse a wake from an agent woken_by leaves out, and nothing reads the key") //nolint:forbidigo // tests.admission.5: the contract waits on the refusal, and the skip names it
		}
		refusedWake(t)
	})
}

// refusedWake holds the roster with woken_by: builder's send to reviewer
// is refused, dry or --apply, naming lead, and starts nothing;
// lead's and a person's pass, and lead's --apply starts reviewer.
func refusedWake(t *testing.T) {
	t.Helper()
	env, as := wokenMachine(t, wokenRoster(t, true))
	if r := as("", "fleet", "check"); r.Code != 0 {
		t.Fatalf("check of a roster with woken_by: exit %d:\n%s", r.Code, r.Out())
	}
	for _, args := range [][]string{{"agent", "send", "reviewer", "review PR 41", "--dry-run"}, {"agent", "send", "reviewer", "review PR 41", "--apply"}} {
		r := as("builder-1", args...)
		if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "lead") || !strings.Contains(r.Out(), "woken_by") {
			t.Errorf("builder-1 %v: exit %d, want refused naming lead and woken_by:\n%s", args, r.Code, r.Out())
		}
	}
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Fatalf("a refused wake started a session:\n%s", c)
	}
	if r := as("", "agent", "send", "reviewer", "review PR 41", "--dry-run"); r.Code != 0 {
		t.Errorf("a person's dry send: exit %d:\n%s", r.Code, r.Out())
	}
	if r := as("lead", "agent", "send", "reviewer", "review PR 41", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Errorf("lead's send --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); strings.Count(c, "new-session -d -s tidy_reviewer") != 1 {
		t.Errorf("lead's send did not wake reviewer once:\n%s", c)
	}
}
