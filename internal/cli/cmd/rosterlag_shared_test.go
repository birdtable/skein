package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// sharedTop is the roster at the top of a shared roster clone: its phase
// and its run logs are in the clone's own repo, and its planner works in
// that repo too, from a worktree of its own.
const sharedTop = `project  = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 1

[phase]
repo = "acme/fleet"
file = "phase.json"

[agents]
planner = { kind = "planner", repo = "acme/fleet" }
`

// sharedSub is a second project's roster in a sub-folder of the same clone,
// its run logs in the clone's repo.
const sharedSub = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 1

[runs]
repo = "acme/fleet"
dir  = "docs/runs/tidy"

[agents]
builder = { kind = "builder", repo = "me/tidy" }
`

// sharedRoster is body parsed as the roster at file, its repos' clones
// mapped as machine.toml's [clones] maps them.
func sharedRoster(t *testing.T, file, body string, clones map[string]string) *formation.Formation {
	t.Helper()
	f, err := rostertree.ParseRoster(file, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	f.Clones = clones
	return f
}

// One roster clone is shared by several projects, as the run logs' repo
// is: one roster at its top, the others in its sub-folders, each naming
// the clone's repo as where its phase or run logs are, and the top one's
// planner working in the same repo from its own worktree. Clean and behind,
// every project's status says so and says the round fast-forwards it,
// and the round does: the top project's round, then the sub-folder
// project's at a later push. A clone that only an agent's repo
// names, with no [phase] or [runs] there, stays refused, and a sub-folder
// roster that names its clone for neither says nothing of it.
//
// What it costs when this fails: the round refuses the shared clone
// every round, status says the round will fast-forward it, the other
// projects say nothing, and a roster change pushed for one of them waits
// until a person pulls the clone by hand.
func TestTheRoundFastForwardsARosterCloneSharedByProjects(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", isolate.TempDir(t))
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{}))
	ctx := context.Background()
	d := envDirs(t)

	top, clone := staleRoster(t)
	sub := filepath.Join(clone, "tidy", "skein.toml")
	if err := os.MkdirAll(filepath.Dir(sub), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sub, []byte(sharedSub), 0o600); err != nil {
		t.Fatal(err)
	}
	clones := map[string]string{"acme/fleet": clone}
	ft, fs := sharedRoster(t, top, sharedTop, clones), sharedRoster(t, sub, sharedSub, clones)

	gitAs(t, clone, "fetch", "-q", "origin")
	for name, f := range map[string]*formation.Formation{"the top roster": ft, "the sub-folder roster": fs} {
		line, unread := rosterBehind(ctx, d, f, f.Path(), false)
		if unread != "" || !strings.Contains(line, "roster is 1 commit behind origin/main, not applied: its checkout is clean, and the watch fast-forwards it at its next round") {
			t.Errorf("%s's status, the clone clean and behind: %q %q", name, line, unread)
		}
	}

	applied, line, unread := rosterCurrent(ctx, d, ft)
	if line != "" || unread != "" || !strings.Contains(applied, "1 commit applied (") {
		t.Fatalf("the top project's round: %q %q %q", applied, line, unread)
	}
	if head, want := gitAs(t, clone, "rev-parse", "HEAD"), gitAs(t, clone, "rev-parse", "origin/main"); head != want {
		t.Fatalf("after the round the clone is at %s, origin/main at %s", head, want)
	}

	// a later push, read at the sub-folder project's round, its minute
	// since the last fetch gone by
	seed := filepath.Join(isolate.TempDir(t), "seed")
	gitAs(t, clone, "clone", "-q", gitAs(t, clone, "remote", "get-url", "origin"), seed)
	_ = os.WriteFile(filepath.Join(seed, "phase.json"), []byte(`{"phase":"building"}`), 0o600)
	gitAs(t, seed, "add", "phase.json")
	gitAs(t, seed, "commit", "-q", "-m", "the phase is building")
	gitAs(t, seed, "push", "-q", "origin", "main")
	old := time.Now().Add(-2 * rosterFetchAge)
	if err := os.Chtimes(filepath.Join(clone, ".git", "FETCH_HEAD"), old, old); err != nil {
		t.Fatal(err)
	}
	applied, line, unread = rosterCurrent(ctx, d, fs)
	if line != "" || unread != "" || !strings.Contains(applied, "1 commit applied (") || !strings.Contains(applied, "the phase is building") {
		t.Fatalf("the sub-folder project's round: %q %q %q", applied, line, unread)
	}
	if _, err := os.Stat(filepath.Join(clone, "phase.json")); err != nil {
		t.Errorf("the push the second round applied is not in the checkout: %v", err)
	}

	// controls: only an agent's repo names the clone, so it stays refused,
	// and said so in status too; a sub-folder roster naming another repo
	// for its run logs says nothing of the clone
	top, clone = staleRoster(t)
	f := sharedRoster(t, top, strings.Replace(sharedTop, "[phase]\nrepo = \"acme/fleet\"\nfile = \"phase.json\"\n", "", 1), map[string]string{"acme/fleet": clone})
	gitAs(t, clone, "fetch", "-q", "origin")
	const refused = "not applied: it is also the main clone of a repo the roster's agents work in"
	if line, _ := rosterBehind(ctx, d, f, f.Path(), false); !strings.Contains(line, refused) {
		t.Errorf("status, a clone only an agent's repo names: %q", line)
	}
	if applied, line, _ := rosterCurrent(ctx, d, f); applied != "" || !strings.Contains(line, refused) {
		t.Errorf("the round, a clone only an agent's repo names: %q %q", applied, line)
	}
	sub = filepath.Join(clone, "tidy", "skein.toml")
	_ = os.MkdirAll(filepath.Dir(sub), 0o700)
	_ = os.WriteFile(sub, []byte(sharedSub), 0o600)
	f = sharedRoster(t, sub, sharedSub, map[string]string{"acme/fleet": filepath.Join(isolate.TempDir(t), "elsewhere")})
	if line, unread := rosterBehind(ctx, d, f, f.Path(), false); line != "" || unread != "" {
		t.Errorf("a sub-folder roster whose run logs are in another clone: %q %q", line, unread)
	}
}
