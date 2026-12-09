package prune

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A project's folder in skein's state is its registered roster's (D19): a
// remove from another roster of that project's name deletes nothing of it,
// naming the roster that owns it, while the registered roster's own remove
// takes the same folder; a registry that can't be read keeps it too (R5),
// and so does a plan handed no roster (G-526, #2505).
//
// What it costs when this fails: a copy of a roster, checked out elsewhere
// with the same project name, removes an agent and deletes the folder of
// the registered roster's agent of that name.
func TestRemoveKeepsAFolderAnotherRosterOwns(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}
	ours, theirs := filepath.Join(isolate.TempDir(t), "skein.toml"), filepath.Join(isolate.TempDir(t), "skein.toml")
	for _, f := range []string{ours, theirs} {
		if err := os.WriteFile(f, []byte(acmeRoster), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registry.Register(d, "acme", theirs, time.Now()); err != nil {
		t.Fatal(err)
	}
	made(t, d.State, "acme/agents/old-one/scratch")
	removed := func(roster string) Item {
		t.Helper()
		items, err := ForRemoved(context.Background(), "old-one", Deps{
			Registry: registered{}, Dirs: d, Project: "acme", Roster: roster, Now: time.Now(),
			Alive: func(context.Context, string, string) (bool, string) { return false, "" },
		})
		if err != nil || len(items) != 1 {
			t.Fatalf("remove's plan from %s: %+v, %v", roster, items, err)
		}
		return items[0]
	}
	if it := removed(ours); it.Delete || !strings.Contains(it.Why, "the roster at "+theirs+"'s") || !strings.Contains(it.Why, "so it stays") {
		t.Errorf("a remove from another roster of acme: %+v", it)
	}
	if it := removed(""); it.Delete {
		t.Errorf("a remove handed no roster deletes acme's folder: %+v", it)
	}
	if it := removed(theirs); !it.Delete {
		t.Errorf("the registered roster's own remove keeps its orphan: %+v", it)
	}
	projectfake.At(d.State).(*projectfake.Projects).Down = errors.New("the Engine does not answer")
	if it := removed(theirs); it.Delete || !strings.Contains(it.Why, "could not be read, so it stays (R5)") {
		t.Errorf("a remove while the registry can't be read: %+v", it)
	}
}
