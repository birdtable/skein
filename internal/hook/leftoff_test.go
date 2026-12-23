package hook

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
)

// A renamed agent's brief gives the last NOW line it wrote under a name it had, until it
// writes one under its own. A line of a later day under that name is another agent's, the
// last name with a line wins, and former names that can't be read are unread, never "no
// NOW line".
//
// What it costs when this fails: a renamed seat starts with no pointer to where it left
// off, or on another agent's work.
func TestARenamedAgentsBriefGivesTheLineItLeftOffAt(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	renamed := time.Date(2026, 12, 20, 12, 39, 0, 0, time.UTC)
	const before, dayOf, after = "docs/runs/shop/2026-12-19.md", "docs/runs/shop/2026-12-20.md", "docs/runs/shop/2026-12-21.md"
	for name, c := range map[string]struct {
		logs map[string]string
		had  []string // the names it had, the first first
		want string
	}{
		"under the old name":       {map[string]string{before: "NOW (old): earlier", dayOf: "NOW (old): resume at #41"}, []string{"old"}, "NOW (old): resume at #41  (" + dayOf + ":1)"},
		"its own line first":       {map[string]string{before: "NOW (builder-2): mine", dayOf: "NOW (old): resume at #41"}, []string{"old"}, "NOW (builder-2): mine  (" + before + ":1)"},
		"another took the name":    {map[string]string{before: "NOW (old): resume at #41", after: "NOW (old): theirs"}, []string{"old"}, "NOW (old): resume at #41  (" + before + ":1)"},
		"only the other's line":    {map[string]string{after: "NOW (old): theirs"}, []string{"old"}, "no NOW (builder-2): line"},
		"two names, the last":      {map[string]string{before: "NOW (older): first", dayOf: "NOW (old): second"}, []string{"older", "old"}, "NOW (old): second"},
		"the last has none":        {map[string]string{before: "NOW (older): first"}, []string{"older", "old"}, "NOW (older): first"},
		"never renamed, no line":   {map[string]string{dayOf: "NOW (old): not its own"}, nil, "no NOW (builder-2): line"},
		"the names could not read": {map[string]string{dayOf: "NOW (old): resume at #41"}, []string{"old", ""}, "unread: the names it had before"},
	} {
		x := newFixture(t, "builder-2", "building")
		x.d.Runs = func(*formation.Formation, formation.Runs) (runlog.Source, error) {
			return runlog.Fake{Logs: c.logs}, nil
		}
		dir, err := x.d.Dirs.Agent("acme", "builder-2")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, had := range c.had {
			if had == "" { // the file an earlier name made, no longer whole
				spoil(t, dir)
				continue
			}
			if err := agentdir.KeepFormer(dir, had, renamed); err != nil {
				t.Fatal(err)
			}
		}
		p, err := x.d.Load("acme")
		if err != nil {
			t.Fatal(err)
		}
		if b := Brief(context.Background(), p, "builder-2", x.d); !strings.Contains(b, "left off         "+c.want) {
			t.Errorf("%s: want %q in\n%s", name, c.want, b)
		}
	}
}

// spoil cuts every file in dir to its first byte.
func spoil(t *testing.T, dir string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) == 0 {
		t.Fatalf("no file to spoil in %s: %v", dir, err)
	}
	for _, e := range ents {
		if err := os.Truncate(filepath.Join(dir, e.Name()), 1); err != nil {
			t.Fatal(err)
		}
	}
}
