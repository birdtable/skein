package loop_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A kind's max set in its kinds/<kind>.toml is a limit the Host is given.
//
// What it costs when this fails: R4's kind max holds no kind the roster
// declares in kinds/, and instances start past it.
func TestAKindFilesMaxIsALimit(t *testing.T) {
	t.Parallel()
	f, err := rostertree.LoadRoster(paths.Dirs{}, filepath.Join("..", "..", "..", "app", "rostertree", "testdata", "acme.toml"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	got := loop.Limits(f, nil, at)
	for _, want := range []spec.GivenLimit{{Name: "max.reviewer", Amount: 2, At: at}, {Name: "max.scout", Amount: 4, At: at}} {
		if !slices.Contains(got, want) {
			t.Errorf("limits %+v hold no %+v", got, want)
		}
	}
}
