package cmd

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The reading a launcher holds a workspace by is status's own: the
// runtime's list in every home and the record's pid, matched to the roster
// as status matches it. An agent the roster no longer names, an orphan's,
// is matched in the folder the launcher recorded. A list, a home or a
// process that can't be read is said, never read as idle (R5). A home whose
// own list failed is unread whatever its records say, even a stale record
// whose pid is dead: a session the records miss may run (in a live run the
// list exited 1, and setup would have moved the workspace that status read
// as unknown).
//
// What it costs when this fails: a move or an orphan sweep reads a session
// that runs as gone, and archives the workspace it runs in.
func TestSessionAliveIsStatussOwnReading(t *testing.T) {
	d := ownDirs(t)
	f, err := rostertree.ParseRoster("skein.toml", []byte(soloRoster))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := f.Agent("builder")
	dir := target(t.Context(), d, f, a).Dir
	was := filepath.Join(d.Home, "old")
	builder := spec.SessionRead{Record: spec.Session{SessionID: "s1", PID: 42, Cwd: dir, ProcStart: "then"}}
	old := spec.SessionRead{Record: spec.Session{SessionID: "s2", PID: 43, Cwd: was, ProcStart: "then"}}
	swap(t, &proc.StartOf, func(pid int) (string, error) {
		if pid == 99 {
			return "", proc.ErrGone
		}
		return "then", nil
	})
	stale := spec.SessionRead{Record: spec.Session{SessionID: "s3", PID: 99, Cwd: dir, ProcStart: "then"}}
	alive := statusRead{dirs: d}.sessionAlive(f)
	for _, c := range []struct {
		name, agent, dir string
		reads            []spec.SessionRead
		unread, noList   []string
		listE            error
		runs             bool
		why              string
	}{
		{name: "a roster agent that runs", agent: "builder", reads: []spec.SessionRead{builder}, runs: true},
		{name: "a roster agent with no session", agent: "builder", reads: []spec.SessionRead{old}},
		{name: "an orphan in its recorded folder", agent: "old", dir: was, reads: []spec.SessionRead{builder, old}, runs: true},
		{name: "an orphan elsewhere", agent: "old", dir: was + "er", reads: []spec.SessionRead{old}},
		{name: "a home unread", agent: "builder", unread: []string{"work: down"}, why: "not read: work: down"},
		{name: "no homes", agent: "old", dir: was, listE: errors.New("no HOME"), why: "could not find Claude's config homes: no HOME"},
		{name: "a stale record, its pid dead", agent: "builder", reads: []spec.SessionRead{stale}},
		{name: "a stale record, its pid dead, and the list failed", agent: "builder", reads: []spec.SessionRead{stale},
			unread: []string{"work: claude agents --json: exit status 1"}, noList: []string{"work: claude agents --json: exit status 1"},
			why: "the runtime's own session list could not be read, so a session its records miss may run: work: claude agents --json: exit status 1"},
	} {
		swap(t, &readListing, func(context.Context, paths.Dirs) ([]spec.SessionRead, []string, []string, error) {
			return c.reads, c.unread, c.noList, c.listE
		})
		if runs, why := alive(context.Background(), c.agent, c.dir); runs != c.runs || why != c.why {
			t.Errorf("%s: %v %q, want %v %q", c.name, runs, why, c.runs, c.why)
		}
	}
}
