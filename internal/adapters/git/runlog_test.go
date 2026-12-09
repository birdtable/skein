package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A run-log line is committed onto origin's main as just fetched, never
// onto the clone's stale checkout: the clone was made, and origin's main
// moved on, so the commit's parent is origin's newest and its log keeps
// origin's lines with the new one after them. The clone's branch, index and
// files are as they were. A second line on the same base keeps the first
// one out, as a push would have to bring it in.
//
// What it costs when this fails: a seat's NOW line lands on a stale base and
// its push is refused, or a commit drops lines other seats pushed since the
// clone was fetched, or the roster's clone is moved under the Engine.
func TestALineIsCommittedOntoOriginsFreshMainNotTheStaleClone(t *testing.T) {
	t.Parallel()
	clone, head := behind(t)
	origin := filepath.Join(filepath.Dir(clone), "fleet.git")
	seed := filepath.Join(filepath.Dir(clone), "seed")
	_ = os.MkdirAll(filepath.Join(seed, "docs", "runs"), 0o700)
	_ = os.WriteFile(filepath.Join(seed, "docs", "runs", "today.md"), []byte("NOW (hub): first"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "hub's line")
	gitIn(t, seed, "push", "-q", "origin", "main")
	fresh := gitIn(t, seed, "rev-parse", "HEAD")

	commit, base, err := Writer{}.CommitLine(t.Context(), spec.RunLogLine{Clone: clone, Branch: "main", Runs: "docs/runs", File: "docs/runs/today.md", Text: "NOW (builder-2): second", Message: "runs: builder-2"})
	if err != nil {
		t.Fatal(err)
	}
	if base != fresh {
		t.Errorf("the line sits on %s, want origin's newest main %s", base, fresh)
	}
	if p := gitIn(t, clone, "rev-parse", commit+"^"); p != fresh {
		t.Errorf("the commit's parent is %s, want %s", p, fresh)
	}
	if got := gitIn(t, clone, "show", commit+":docs/runs/today.md"); got != "NOW (hub): first\nNOW (builder-2): second" {
		t.Errorf("the log reads %q", got)
	}
	if got := gitIn(t, clone, "show", commit+":skein.toml"); got != "cap = 2" {
		t.Errorf("the commit's other files are not origin's: skein.toml reads %q", got)
	}
	if h := gitIn(t, clone, "rev-parse", "HEAD"); h != head {
		t.Errorf("the clone's HEAD moved to %s, want %s", h, head)
	}
	if s := gitIn(t, clone, "status", "--porcelain"); s != "" {
		t.Errorf("the clone's tree changed:\n%s", s)
	}
	if got := gitIn(t, origin, "rev-parse", "main"); got != fresh {
		t.Errorf("origin's main moved to %s: nothing was to be pushed", got)
	}
}

// A file origin lacks is made with the line alone. A file outside the runs
// folder, or not a .md file in it, and a line holding a line break or
// nothing, are refused before git runs.
//
// What it costs when this fails: a new day's log can't be started, the
// Engine's push changes the roster or a script in the run repo, or one line
// writes two, the second a forged NOW line.
func TestANewDaysLogIsMadeAndALineOutsideTheRunsFolderIsRefused(t *testing.T) {
	t.Parallel()
	clone, _ := behind(t)
	commit, _, err := Writer{}.CommitLine(t.Context(), spec.RunLogLine{Clone: clone, Branch: "main", Runs: "docs/runs", File: "docs/runs/new.md", Text: "NOW (hub): a new day", Message: "runs: hub"})
	if err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, clone, "show", commit+":docs/runs/new.md"); got != "NOW (hub): a new day" {
		t.Errorf("the new log reads %q", got)
	}
	for _, file := range []string{"skein.toml", "docs/runs/../../skein.toml", "docs/runs/x.sh", "docs/runs", "/docs/runs/x.md", "docs/runsx/a.md"} {
		if _, _, err := (Writer{}).CommitLine(t.Context(), spec.RunLogLine{Clone: clone, Branch: "main", Runs: "docs/runs", File: file, Text: "NOW (hub): x", Message: "runs"}); err == nil || !strings.Contains(err.Error(), "run log") {
			t.Errorf("file %q: %v, want it refused as outside the runs folder", file, err)
		}
	}
	for _, line := range []string{"NOW (hub): one\nNOW (lead): forged", "  "} {
		if _, _, err := (Writer{}).CommitLine(t.Context(), spec.RunLogLine{Clone: clone, Branch: "main", Runs: "docs/runs", File: "docs/runs/new.md", Text: line, Message: "runs"}); err == nil || !strings.Contains(err.Error(), "line") {
			t.Errorf("line %q: %v, want it refused", line, err)
		}
	}
}
