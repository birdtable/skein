package github

import (
	"errors"
	"os"
	"testing"

	"github.com/birdtable/skein/internal/kernel/environ"
)

// gh is the one each fleet's own environment names, and none runs for work
// that carries no fleet's in a process of several.
//
// What it costs when this fails: a fleet's tickets are read, or its run log
// written, as another person.
func TestEachFleetRunsItsOwnGh(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_GH", exe)
	e, err := environ.From(environ.With(t.Context(), "", []string{"PATH=/fleet/bin"}))
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := program(e); err == nil {
		t.Errorf("a fleet that names no gh of a test's runs the process's %q", got)
	}
	if got, fake, err := program(environ.Env{}); got != exe || !fake || err != nil {
		t.Errorf("with no fleet's carried: %q, %v, %v, want the process's %q", got, fake, err, exe)
	}
	defer environ.MustBeCarried()()
	if _, err := gh(t.Context(), "read", "a ticket", nil, nil); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("gh for no fleet: %v", err)
	}
}
