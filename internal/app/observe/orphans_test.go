package observe

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// leaving is a launcher that leaves workspaces behind and lays them out:
// its Orphans answers orphans whatever declared says, as a launcher
// gone wrong would, and its Moves answers moves.
type leaving struct {
	spec.Launcher
	orphans []spec.Orphan
	moves   []spec.Move
	err     error
}

func (l leaving) Orphans(context.Context, string, func(string) bool) ([]spec.Orphan, error) {
	return l.orphans, l.err
}

func (leaving) ArchiveOrphan(context.Context, string, spec.Orphan) error { return nil }

func (l leaving) Moves(context.Context, string, []string) ([]spec.Move, error) { return l.moves, l.err }

func (leaving) Move(context.Context, string, spec.Move) error { return nil }

// bare is a launcher with no role: it makes nothing to leave behind.
type bare struct{ spec.Launcher }

// A roster declares its agents and the instances of its kinds, and no
// other name: not an instance of a kind it lacks, nor a kind's name with a
// suffix that is not four hex digits.
//
// What it costs when this fails: setup --apply archives the workspace of
// an agent the roster declares, or keeps one of an agent it dropped.
func TestARosterDeclaresItsAgentsAndItsKindsInstances(t *testing.T) {
	t.Parallel()
	declared := Declared([]string{"hub", "builder-2"}, []string{"reviewer"})
	for name, want := range map[string]bool{
		"hub": true, "builder-2": true, "reviewer-0a3f": true,
		"builder-3": false, "reviewer": false, "reviewer-xyz1": false, "reviewer-0a3f1": false, "tester-0a3f": false, "": false,
	} {
		if got := declared(name); got != want {
			t.Errorf("declared(%q) = %v, want %v", name, got, want)
		}
	}
}

// Orphans holds R2 itself: a launcher's answer that names a declared
// agent is not an orphan, and one made for no agent or for a gone one is.
//
// What it costs when this fails: a declared agent's workspace is archived
// on setup's --apply.
func TestAnOrphanIsNeverADeclaredAgents(t *testing.T) {
	t.Parallel()
	l := leaving{orphans: []spec.Orphan{{Agent: "hub", Name: "a"}, {Agent: "builder-3", Name: "b"}, {Name: "c"}, {Agent: "reviewer-0a3f", Name: "d"}}}
	found, err := Orphans(t.Context(), l, "acme", Declared([]string{"hub"}, []string{"reviewer"}))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, o := range found {
		names = append(names, o.Name)
	}
	if !slices.Equal(names, []string{"b", "c"}) {
		t.Errorf("orphans = %v, want [b c]: only those made for no agent or for one the roster dropped", names)
	}
}

// A launcher that leaves nothing behind, or lays nothing out, has no
// orphans and no moves, and that is no error; a launcher's error is
// passed on.
//
// What it costs when this fails: tmux's projects fail setup and doctor,
// or a launcher that could not be read reads as having nothing.
func TestALauncherWithoutTheRoleHasNoneAndAnErrorIsPassedOn(t *testing.T) {
	t.Parallel()
	all := func(string) bool { return false }
	if o, err := Orphans(t.Context(), bare{}, "acme", all); o != nil || err != nil {
		t.Errorf("orphans of a bare launcher = %v, %v, want none and no error", o, err)
	}
	if m, err := Moves(t.Context(), bare{}, "acme", []string{"hub"}); m != nil || err != nil {
		t.Errorf("moves of a bare launcher = %v, %v, want none and no error", m, err)
	}
	unread := errors.New("superset is not answering")
	if _, err := Orphans(t.Context(), leaving{err: unread}, "acme", all); !errors.Is(err, unread) {
		t.Errorf("orphans' error = %v, want %v", err, unread)
	}
	moves := []spec.Move{{Agent: "hub", From: "one", To: "two"}}
	if m, err := Moves(t.Context(), leaving{moves: moves, err: unread}, "acme", []string{"hub"}); !errors.Is(err, unread) || !slices.Equal(m, moves) {
		t.Errorf("moves = %v, %v, want %v and %v", m, err, moves, unread)
	}
}
