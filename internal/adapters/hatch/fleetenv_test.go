package hatch

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// hatch is the one each fleet's own environment names, and none runs for
// work that carries no fleet's in a process of several.
//
// What it costs when this fails: one fleet's start arms its clone with
// another person's hatch.
func TestEachFleetRunsItsOwnHatch(t *testing.T) {
	dir := isolate.TempDir(t)
	t.Setenv(Var, filepath.Join(dir, "own"))
	for _, fleet := range []string{"acme", "tidy"} {
		want := filepath.Join(dir, fleet)
		e, err := environ.From(environ.With(t.Context(), "", []string{Var + "=" + want}))
		if err != nil {
			t.Fatal(err)
		}
		if got, _, err := program(e, dir); got != want || err != nil {
			t.Errorf("%s runs %q, %v, want %q", fleet, got, err, want)
		}
	}
	defer environ.MustBeCarried()()
	if _, _, err := run(t.Context(), dir, "arm", "hooks", "origin/main"); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("hatch for no fleet: %v", err)
	}
}
