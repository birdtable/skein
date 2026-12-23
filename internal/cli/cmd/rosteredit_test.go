package cmd

import (
	"os"
	"path/filepath"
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

// editedRoster is a roster clone in step with its origin but for one pushed
// commit that writes file, with its skein.toml edited and not committed.
func editedRoster(t *testing.T, file string) (roster, clone string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", isolate.TempDir(t))
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{}))
	roster, clone = staleRoster(t)
	gitAs(t, clone, "fetch", "-q", "origin")
	gitAs(t, clone, "merge", "-q", "--ff-only", "origin/main")
	seed := filepath.Join(isolate.TempDir(t), "seed")
	gitAs(t, clone, "clone", "-q", gitAs(t, clone, "remote", "get-url", "origin"), seed)
	writeFile(t, filepath.Join(seed, file), "pushed\n")
	gitAs(t, seed, "add", "-f", ".")
	gitAs(t, seed, "commit", "-q", "-m", "a pushed "+file)
	gitAs(t, seed, "push", "-q", "origin", "main")
	gitAs(t, clone, "fetch", "-q", "origin")
	writeFile(t, roster, "cap = 7\n")
	return roster, clone
}

// readAs is the file at path, "" for none.
func readAs(path string) string {
	b, _ := os.ReadFile(path) // the test's own file: one that is not there is ""
	return string(b)
}

// The round fast-forwards a roster clone past an edit no pushed commit
// touches. The edit is still there, and status names it before and after.
//
// What it costs when this fails: a machine with one edit of its own in the
// roster stays hundreds of commits behind it, and its top agents are told so
// after every push.
func TestTheRoundFastForwardsPastAnEditThePushedCommitsDoNotTouch(t *testing.T) { //nolint:paralleltest // serial: it swaps GitWrite and sets the environment
	roster, clone := editedRoster(t, "card.md")
	stated := func(want string) {
		t.Helper()
		if line, unread := rosterStated(t.Context(), envDirs(t), rosterOf(t, roster)); !strings.Contains(line, want) || unread != "" {
			t.Errorf("status says %q, unread %q, want %q", line, unread, want)
		}
	}
	stated("roster is 1 commit behind origin/main, not applied: skein.toml is changed and not committed, which the incoming commits do not touch, and the watch fast-forwards it at its next round")
	applied, line, unread := rosterCurrent(t.Context(), envDirs(t), rosterOf(t, roster))
	if !strings.Contains(applied, "1 commit applied") || line != "" || unread != "" {
		t.Fatalf("the round: applied %q, line %q, unread %q", applied, line, unread)
	}
	if got := readAs(roster); got != "cap = 7\n" {
		t.Errorf("the edit after the round: %q", got)
	}
	if readAs(filepath.Join(clone, "card.md")) != "pushed\n" || gitAs(t, clone, "rev-parse", "HEAD") != gitAs(t, clone, "rev-parse", "origin/main") {
		t.Error("the pushed commit is not checked out")
	}
	stated("roster differs from origin/main here: skein.toml is changed and not committed")
	if line, unread := rosterBehind(t.Context(), envDirs(t), nil, roster, false); line != "" || unread != "" {
		t.Errorf("check and doctor say %q, unread %q of a clone in step", line, unread)
	}
}

// What the pushed commits write is left alone and named: the round merges
// nothing, and the note its third round makes names the path and says the
// merge waits on it. An edit git status is told to skip is named too, from
// git's own refusal, and so is an ignored file, which git would replace.
//
// What it costs when this fails: a person's file is written over, or a note
// asks for a merge that can't go through and does not say what is in its way.
func TestTheNoteNamesThePathTheMergeWaitsOn(t *testing.T) { //nolint:paralleltest // serial: it swaps GitWrite and sets the environment
	for _, c := range []struct{ name, pushed, mine, setup string }{ //nolint:paralleltest // serial, as the test is
		{"an edit", "skein.toml", "skein.toml", ""},
		{"an edit git status skips", "skein.toml", "skein.toml", "update-index --skip-worktree skein.toml"},
		{"an ignored file", "notes.local", "notes.local", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			roster, clone := editedRoster(t, c.pushed)
			writeFile(t, filepath.Join(clone, ".git", "info", "exclude"), "*.local\n")
			writeFile(t, filepath.Join(clone, c.mine), "mine\n")
			if c.setup != "" {
				gitAs(t, clone, strings.Fields(c.setup)...)
			}
			f, err := rostertree.ParseRoster(roster, []byte(stuckRosterBody))
			if err != nil {
				t.Fatal(err)
			}
			head := gitAs(t, clone, "rev-parse", "HEAD")
			var k stuckRoster
			var told []watch.Finding
			for i := range rosterStuckRounds {
				told = k.note(rosterStepOf(t.Context(), envDirs(t), f, plan.BySkein), f, time.Date(2026, 12, 13, 10, i, 0, 0, time.UTC))
			}
			if len(told) != 1 || !strings.Contains(told[0].Detail, "; the merge waits on "+c.mine+": ") || !strings.Contains(told[0].Detail, " merge --ff-only --no-overwrite-ignore origin/main applies them") {
				t.Errorf("the note: %+v", told)
			}
			if got := readAs(filepath.Join(clone, c.mine)); got != "mine\n" || gitAs(t, clone, "rev-parse", "HEAD") != head {
				t.Errorf("the round changed the clone: %s holds %q", c.mine, got)
			}
		})
	}
}

// Status answered from the Engine's reading names an edit of a clone in step,
// as a live read does.
//
// What it costs when this fails: a machine runs a roster nobody pushed, and
// status says so or not by which way it was answered.
func TestTheEnginesReadingNamesAnEditOfARosterInStep(t *testing.T) { //nolint:paralleltest // serial: it swaps GitWrite and sets the environment
	roster, clone := editedRoster(t, "card.md")
	swap(t, &keptGitWithin, time.Minute) // a loaded machine's git is not what this asks
	gitAs(t, clone, "merge", "-q", "--ff-only", "origin/main")
	var r StatusReport
	markKeptGit(t.Context(), envDirs(t), rosterOf(t, roster), &r)
	if r.Roster != "roster differs from origin/main here: skein.toml is changed and not committed" {
		t.Errorf("status from the Engine's reading says %q, unread %q", r.Roster, r.Unread)
	}
}
