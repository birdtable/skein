package prune

import (
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// An instance of a kind declared in kinds/ is the roster's, as an agent is.
//
// What it costs when this fails: a live kind's instance folder reads as no
// agent's, an orphan prune may take.
func TestAnInstanceOfAKindFileIsDeclared(t *testing.T) {
	t.Parallel()
	f, err := rostertree.LoadRoster(paths.Dirs{}, filepath.Join("..", "..", "app", "rostertree", "testdata", "acme.toml"))
	if err != nil {
		t.Fatal(err)
	}
	named := declared(f)
	for _, n := range []string{"hub", "scout-ab12", "reviewer-0f3c"} {
		if !named(n) {
			t.Errorf("%s is not declared", n)
		}
	}
	if named("ghost-ab12") {
		t.Error("ghost-ab12 is declared, and no kind is called ghost")
	}
}
