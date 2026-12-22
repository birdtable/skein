package superset

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/layout"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// idleInSuperset starts hub in clone in its own folder and closes its
// terminal, so Superset lists none in its workspace, then gives it session
// and alive as skein's own reading of its session.
func idleInSuperset(t *testing.T, alive func(ctx context.Context, agent, dir string) (bool, string)) (*Launcher, string, spec.Handle) {
	t.Helper()
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: t.TempDir()}
	h, err := s.Start(ctx, "acme", "hub", cmdFor("hub"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	s.Layout = func(string) string { return layout.Session }
	s.Alive = alive
	return s, dir, h
}

// Superset's terminal list is not the only word on whether a
// workspace is in use. Live on Superset 1.40.0 it listed no terminal for a
// workspace a Claude session ran in, as a child of the app. So a workspace
// whose terminal list is empty, while skein's own reading of the agent's
// session (Claude's list and its pid, as status reads them) says it runs,
// is held as running: its move waits for its next start, a start does not
// archive it, an orphan sweep leaves it, and each says which source held
// it. The reading is asked about the folder the record says the session ran
// in, for an agent the roster may no longer name.
//
// What it costs when this fails: a move or a sweep archives a workspace a
// Claude session still runs in, and a person loses that session's chat, or,
// for a session workspace, its scratch folder.
func TestAWorkspaceSkeinsReadingSaysRunsIsHeldThoughSupersetListsNoTerminal(t *testing.T) {
	var asked []string
	s, dir, h := idleInSuperset(t, func(_ context.Context, agent, d string) (bool, string) {
		asked = append(asked, agent+" in "+d)
		return true, ""
	})
	ctx := context.Background()
	if live, err := s.running(ctx, h.Key); err != nil || len(live) != 0 {
		t.Fatalf("superset lists %v (%v), want no terminal", live, err)
	}
	moves, err := s.Moves(ctx, "acme", []string{"hub"})
	if err != nil || len(moves) != 1 || !moves[0].Live || !strings.Contains(moves[0].Held, "skein's own reading of hub's session") {
		t.Fatalf("moves: %v %+v", err, moves)
	}
	if err := s.Move(ctx, "acme", moves[0]); !errors.Is(err, spec.ErrKept) || !strings.Contains(err.Error(), "skein's own reading") {
		t.Errorf("the move: %v", err)
	}
	if _, err := s.Start(ctx, "acme", "hub", cmdFor("hub")); err == nil || !strings.Contains(err.Error(), "skein's own reading of hub's session") {
		t.Errorf("a start into it: %v", err)
	}
	found, err := s.Orphans(ctx, "acme", func(string) bool { return false })
	if err != nil || len(found) != 1 || !found[0].Live || !strings.Contains(found[0].Kept, "skein's own reading of hub's session") {
		t.Fatalf("orphans: %v %+v", err, found)
	}
	if err := s.ArchiveOrphan(ctx, "acme", found[0]); !errors.Is(err, spec.ErrKept) {
		t.Errorf("the orphan's archive: %v", err)
	}
	if c := calledSuperset(t, dir); strings.Contains(c, "workspaces archive") {
		t.Errorf("a workspace skein's reading says runs was archived:\n%s", c)
	}
	if len(asked) == 0 || asked[0] != "hub in "+filepath.FromSlash(cmdFor("hub").Dir) { // the record holds it as this system writes a path
		t.Errorf("the reading was asked %q, want hub in its recorded folder", asked)
	}
}

// A reading of the agent's session that can't be made holds the
// workspace, as a terminal list that can't be read does: it is kept, its
// move waits, and the plan and doctor name what could not be read. Once the
// reading says it does not run, the move goes ahead.
//
// What it costs when this fails: while Claude's list can't be read, every
// workspace with no listed terminal reads as idle and is archived.
func TestAWorkspaceWhoseReadingFailsIsKeptAndNamed(t *testing.T) {
	why := "Claude's list in ~/.claude-b could not be read"
	s, dir, _ := idleInSuperset(t, func(context.Context, string, string) (bool, string) { return false, why })
	ctx := context.Background()
	moves, err := s.Moves(ctx, "acme", []string{"hub"})
	if err != nil || len(moves) != 1 || !moves[0].Live || !strings.Contains(moves[0].Held, "whether hub's session runs could not be read ("+why+")") {
		t.Fatalf("moves: %v %+v", err, moves)
	}
	if err := s.Move(ctx, "acme", moves[0]); !errors.Is(err, spec.ErrKept) {
		t.Errorf("the move: %v", err)
	}
	found, err := s.Orphans(ctx, "acme", func(string) bool { return false })
	if err != nil || len(found) != 1 || found[0].Live || !strings.Contains(found[0].Kept, why) {
		t.Fatalf("orphans: %v %+v", err, found)
	}
	if c := calledSuperset(t, dir); strings.Contains(c, "workspaces archive") {
		t.Errorf("a workspace whose reading failed was archived:\n%s", c)
	}

	s.Alive = func(context.Context, string, string) (bool, string) { return false, "" }
	moves, err = s.Moves(ctx, "acme", []string{"hub"})
	if err != nil || len(moves) != 1 || moves[0].Live || moves[0].Held != "" {
		t.Fatalf("moves once it reads idle: %v %+v", err, moves)
	}
	if err := s.Move(ctx, "acme", moves[0]); err != nil {
		t.Errorf("the idle move: %v", err)
	}
}

// A clean stop's Retire is held like a move, a start's
// move and the sweep. Once the agent stood down and its terminal closed, a
// session skein's reading still finds in the workspace (one a person opened
// in the agent's folder another way, which Superset lists no terminal for),
// or a reading that can't be made, keeps the workspace and its record,
// naming why, as ErrKept; once nothing holds it, it is archived.
//
// What it costs when this fails: an agent's clean stop archives a
// workspace a person's session still runs in, and its chat is gone.
func TestACleanStopKeepsAWorkspaceSomethingStillHolds(t *testing.T) {
	runs, why := true, ""
	s, dir, h := idleInSuperset(t, func(context.Context, string, string) (bool, string) { return runs, why })
	s.Layout = nil // a retire, not a move
	ctx := context.Background()
	if err := s.Retire(ctx, "acme", h, settled); !errors.Is(err, spec.ErrKept) || !strings.Contains(err.Error(), "skein's own reading of hub's session") {
		t.Errorf("a retire while the reading says it runs: %v", err)
	}
	runs, why = false, "Claude's list in ~/.claude-b could not be read"
	if err := s.Retire(ctx, "acme", h, settled); !errors.Is(err, spec.ErrKept) || !strings.Contains(err.Error(), why) {
		t.Errorf("a retire while the reading fails: %v", err)
	}
	if c := calledSuperset(t, dir); strings.Contains(c, "workspaces archive") {
		t.Errorf("a held workspace was archived:\n%s", c)
	}
	if r, err := s.readRecord("acme", "hub"); err != nil || r.Workspace != h.Key {
		t.Errorf("a held workspace's record: %+v %v", r, err)
	}
	why = ""
	if err := s.Retire(ctx, "acme", h, settled); err != nil {
		t.Fatalf("a retire once nothing holds it: %v", err)
	}
	if !strings.Contains(calledSuperset(t, dir), "workspaces archive "+h.Key) {
		t.Error("the workspace nothing holds was not archived")
	}
}
