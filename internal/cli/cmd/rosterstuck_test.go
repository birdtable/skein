package cmd

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/watch"
)

// stuckRosterBody is a roster with one top agent over a builder, and a
// second top agent: both are told of a roster clone that stays behind.
const stuckRosterBody = `project  = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 1

[agents]
hub     = { kind = "orchestrator", repo = "me/hq" }
steward = { kind = "steward", repo = "me/hq" }
builder = { kind = "builder", reports_to = "hub", repo = "me/tidy" }
`

// A roster clone the round leaves behind for one cause three rounds in a
// row is told to the roster's top agents, and only them: once a cause, its
// episode dated from its first round, and again for a new cause. The note
// names the cause, the file in the way and the line that applies the
// commits once it is gone. Here an untracked file sits where a pushed
// commit adds the same path, so no fast-forward is tried; then a changed
// tracked file is in its way; then the clone is cleared and the next round
// moves it, which ends the count. A reading that failed tries nothing and
// leaves the count as it was.
//
// What it costs when this fails: a clone stays behind every round for
// hours, only a line in status says so, and the day's roster changes never
// reach the fleets that read the clone.
func TestARosterCloneLeftBehindThreeRoundsIsToldToTheTopAgentsOnceACause(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", isolate.TempDir(t))
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{}))
	ctx := context.Background()
	d := envDirs(t)

	roster, clone := staleRoster(t)
	f, err := rostertree.ParseRoster(roster, []byte(stuckRosterBody))
	if err != nil {
		t.Fatal(err)
	}
	seed := filepath.Join(isolate.TempDir(t), "seed")
	gitAs(t, clone, "clone", "-q", gitAs(t, clone, "remote", "get-url", "origin"), seed)
	_ = os.MkdirAll(filepath.Join(seed, "plan"), 0o700)
	_ = os.WriteFile(filepath.Join(seed, "plan", "milestones.tsv"), []byte("pushed\n"), 0o600)
	gitAs(t, seed, "add", "plan")
	gitAs(t, seed, "commit", "-q", "-m", "the milestones")
	gitAs(t, seed, "push", "-q", "origin", "main")
	gitAs(t, clone, "fetch", "-q", "origin")
	_ = os.MkdirAll(filepath.Join(clone, "plan"), 0o700)
	inWay := filepath.Join(clone, "plan", "milestones.tsv")
	_ = os.WriteFile(inWay, []byte("a person's own\n"), 0o600)

	var k stuckRoster
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	round := func(i int) []watch.Finding {
		t.Helper()
		return k.note(rosterStepOf(ctx, d, f, plan.BySkein), f, at.Add(time.Duration(i)*time.Minute))
	}
	for i := range 2 {
		if fs := round(i); len(fs) != 0 {
			t.Fatalf("round %d of a clone left behind told %+v", i+1, fs)
		}
	}
	first := round(2)
	if len(first) != 1 {
		t.Fatalf("the third round of a clone left behind: %+v", first)
	}
	fs := first[0]
	line := fs.Line(at.Add(2 * time.Minute))
	at0 := realOf(t, clone)
	for _, want := range []string{"roster clone not fast-forwarded for 2m: " + at0 + " stays behind origin/main: plan/milestones.tsv is not tracked, and the incoming commits write there; the merge waits on plan/milestones.tsv: commit, move or undo what is there, then git -C " + at0 + " merge --ff-only --no-overwrite-ignore origin/main applies them"} {
		if !strings.Contains(line, want) {
			t.Errorf("the note %q, want %q", line, want)
		}
	}
	if fs.Kind != watch.RosterStuck || fs.Operator || fs.Lead != "hub" || !slices.Equal(fs.Senders, []string{"steward"}) || !fs.Since.Equal(at) {
		t.Errorf("the finding: %+v", fs)
	}
	if again := round(3); len(again) != 1 || again[0].Key() != fs.Key() {
		t.Errorf("the fourth round, the same cause, is the same episode: %+v, was %q", again, fs.Key())
	}

	// a reading that failed leaves the count as it was
	if fs := k.note(rosterStep{Unread: "roster lag not read: a timeout"}, f, at.Add(5*time.Minute)); len(fs) != 0 || k.rounds != 4 {
		t.Errorf("an unread round: %+v, %d rounds", fs, k.rounds)
	}

	// a new cause is a new count and a new episode
	_ = os.Remove(inWay)
	_ = os.WriteFile(roster, []byte("cap = 9\n"), 0o600)
	for i := 6; i < 8; i++ {
		if fs := round(i); len(fs) != 0 {
			t.Fatalf("round %d of a new cause told %+v", i, fs)
		}
	}
	next := round(8)
	if len(next) != 1 || next[0].Key() == fs.Key() || !strings.Contains(next[0].Detail, "skein.toml is changed and not committed") || !next[0].Since.Equal(at.Add(6*time.Minute)) {
		t.Errorf("a new cause's third round: %+v", next)
	}

	// cleared, the round moves the clone and the count ends
	gitAs(t, clone, "checkout", "-q", "--", "skein.toml")
	if fs := round(9); len(fs) != 0 || k != (stuckRoster{}) {
		t.Errorf("the round that moved the clone: %+v, the count %+v", fs, k)
	}
	if b, _ := os.ReadFile(inWay); string(b) != "pushed\n" {
		t.Errorf("the pushed file after the fast-forward: %q", b)
	}
}
