package lifecycle

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// lastGit is a spec.Git whose LastCommit answers c and err and counts its
// calls; it reads nothing else.
type lastGit struct {
	spec.Git
	c     spec.LastCommit
	err   error
	calls int
	dir   string
	paths []string
}

func (g *lastGit) LastCommit(_ context.Context, dir string, paths []string) (spec.LastCommit, error) {
	g.calls++
	g.dir, g.paths = dir, paths
	return g.c, g.err
}

// kept is the one configuration version a start keeps through rec, read
// back: its file's name and what it holds.
func kept(t *testing.T, rec *Recorder) (string, configrecord.Config) {
	t.Helper()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if err := rec.Record(d, started("builder-2")); err != nil {
		t.Fatalf("Record: %v", err)
	}
	dir, err := config.Dir(d, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if id := strings.TrimSuffix(f.Name(), ".json"); hex16.MatchString(id) {
			c, err := configrecord.Stored(dir, id)
			if err != nil {
				t.Fatalf("Stored(%s): %v", id, err)
			}
			return f.Name(), c
		}
	}
	t.Fatalf("config/ holds no version: %v", files)
	return "", configrecord.Config{}
}

// A start's version names the roster's last commit when the roster's files
// are as it holds them; one changed since is uncommitted, and one that
// could not be read is unread, never "" (R5). The commit is read once a
// run, at the roster file's folder, over the roster's files.
//
// What it costs when this fails: a version names no commit, or one that is
// not what the start read, and the reviewed-change check (#1983) has
// nothing to ask the forge, or passes a roster edit no one approved.
func TestAStartsVersionNamesItsRostersCommit(t *testing.T) {
	t.Parallel()
	rosterFile := filepath.Join("/fleet", "skein.toml")
	shaA := strings.Repeat("a1", 20)
	for _, tc := range []struct {
		name string
		git  *lastGit
		want string
	}{
		{"clean", &lastGit{c: spec.LastCommit{SHA: shaA, Clean: spec.Yes}}, shaA},
		{"changed since", &lastGit{c: spec.LastCommit{SHA: shaA, Clean: spec.No}}, configrecord.Uncommitted},
		{"its status unread", &lastGit{c: spec.LastCommit{SHA: shaA, Clean: spec.Unread}}, configrecord.Unread},
		{"no repository", &lastGit{err: errors.New("not a git repository")}, configrecord.Unread},
		{"no roster read", nil, configrecord.Unread},
	} {
		rec := NewRecorder(wired{probed{version: "2.1.330"}})
		if tc.git != nil {
			rec = rec.WithRoster(tc.git, rosterFile)
		}
		if _, c := kept(t, rec); c.RosterCommit != tc.want {
			t.Errorf("%s: kept rosterCommit %q, want %q", tc.name, c.RosterCommit, tc.want)
		}
		if tc.git == nil {
			continue
		}
		if tc.git.dir != "/fleet" || !slices.Equal(tc.git.paths, []string{"skein.toml", "skein.md", "kinds", "agents"}) {
			t.Errorf("%s: read %q over %q, want /fleet over the roster's files", tc.name, tc.git.dir, tc.git.paths)
		}
		if err := rec.Record(paths.Dirs{State: isolate.TempDir(t)}, started("builder-3")); err != nil {
			t.Fatal(err)
		}
		if tc.git.calls != 1 {
			t.Errorf("%s: the roster's commit was read %d times in one run, want once", tc.name, tc.git.calls)
		}
	}
}

// The same roster on another commit is the same version: one id, the
// commit beside it and never in it.
//
// What it costs when this fails: every commit to the roster's repo, a run
// log line among them, reads as a new configuration for every agent.
func TestTheSameRosterOnAnotherCommitKeepsOneID(t *testing.T) {
	t.Parallel()
	shaA, shaB := strings.Repeat("a1", 20), strings.Repeat("b2", 20)
	on := func(sha string) (string, configrecord.Config) {
		g := &lastGit{c: spec.LastCommit{SHA: sha, Clean: spec.Yes}}
		return kept(t, NewRecorder(wired{probed{version: "2.1.330"}}).WithRoster(g, "/fleet/skein.toml"))
	}
	nameA, a := on(shaA)
	nameB, b := on(shaB)
	if nameA != nameB {
		t.Errorf("one roster on two commits kept %s and %s, want one id", nameA, nameB)
	}
	if a.RosterCommit != shaA || b.RosterCommit != shaB {
		t.Errorf("kept commits %q and %q, want %q and %q", a.RosterCommit, b.RosterCommit, shaA, shaB)
	}
}
