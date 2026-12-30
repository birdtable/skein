package prune

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What a closed agent's prune deletes is asked for in each turn of the fleet:
// an agent that starts between two turns keeps all the second would have
// taken, under its own name, and no file is deleted while a turn is held.
func TestAClosedAgentsPruneAsksInEachTurn(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	var items []Item
	for i := range atOnce + 1 {
		it := Item{Path: filepath.Join(dir, fmt.Sprintf("%03d", i)), Delete: true}
		if err := os.WriteFile(it.Path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		items = append(items, it)
	}
	left := func() int {
		ents, err := os.ReadDir(dir)
		if err != nil {
			t.Error(err)
		}
		return len(ents)
	}
	turns, before := 0, 0
	gone, failed, stays := Closed{
		Plan: func(context.Context) ([]Item, error) { return append(items, Item{Path: dir, Why: "kept"}), nil },
		Turn: func(context.Context) (func(), bool) {
			turns++
			before = left()
			return func() {
				if n := left(); n != before {
					t.Errorf("turn %d: %d of %d files left as it is let go, want each only renamed", turns, n, before)
				}
			}, true
		},
		Stays: func(context.Context) string {
			if turns == 2 {
				return "it runs again"
			}
			return ""
		},
	}.Prune(t.Context())
	if len(gone) != atOnce || len(failed) != 0 || stays != "it runs again" || turns != 2 {
		t.Errorf("%d gone, failed %q, stays %q, after %d turns", len(gone), failed, stays, turns)
	}
	if _, err := os.Stat(items[atOnce].Path); err != nil || left() != 1 {
		t.Errorf("%d files left, the last: %v; want it alone, as it was", left(), err)
	}
}
