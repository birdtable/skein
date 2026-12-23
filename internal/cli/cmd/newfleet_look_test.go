package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder in no repo is said to be in none, one whose .git can't be used is
// unread, and neither gives init a repo.
//
// What it costs when this fails: a person is told their broken clone is no
// repo, or init writes a repo nobody named.
func TestAFoldersRepoIsReadOrSaidUnread(t *testing.T) {
	t.Parallel()
	none := isolate.TempDir(t)
	if got := repoAt(t.Context(), none); got != (initfleet.Repo{Is: spec.No}) {
		t.Errorf("a folder in no repo is %+v", got)
	}
	broken := isolate.TempDir(t)
	if err := os.Mkdir(filepath.Join(broken, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if got := repoAt(t.Context(), broken); got.Is != spec.Unread {
		t.Errorf("a folder whose .git holds nothing is %+v, not unread", got)
	}
	for _, dir := range []string{none, broken} {
		if got := OriginOf(t.Context(), dir); got != "" {
			t.Errorf("%s has the origin %q", dir, got)
		}
	}
}

// The agents' program is said with the version it answered and its home's login,
// and a launcher that a test keeps from running is unread, never found.
//
// What it costs when this fails: New fleet says tmux is here from a look that
// failed, or not which Claude a fleet would run.
func TestTheToolsHereAreTheOnesThatAnswered(t *testing.T) {
	t.Parallel()
	agent, launchers := toolsHere(t.Context(), envDirs(t))
	if want := (initfleet.Tool{Name: "claude", Here: spec.Yes, Version: "2.1.304", Asked: true, Login: spec.Yes}); agent != want {
		t.Errorf("the agents' program is %+v, not the stand-in's %+v", agent, want)
	}
	for _, l := range launchers {
		if l.Name == "" || l.Here == spec.Yes {
			t.Errorf("a launcher that could not be asked is %+v", l)
		}
	}
}
