package cmd

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// listing is a launcher whose list ends in err.
type listing struct {
	spec.Launcher
	err error
}

func (l listing) List(context.Context, string) ([]spec.Handle, error) { return nil, l.err }

// Status says Orca is down where its list does, and nothing otherwise.
//
// What it costs when this fails: an agent reads idle, and the first word of
// Orca being closed is a refused start.
func TestStatusSaysOrcaIsDown(t *testing.T) {
	t.Parallel()
	down := listing{err: fmt.Errorf("listing: %w", spec.ErrOrcaDown)}
	if got := orcaDown(t.Context(), down, "acme"); got != "Orca isn't running: skein can't start, pause or stop its agents until it is." {
		t.Errorf("with Orca down status says %q", got)
	}
	for _, err := range []error{nil, errors.New("cut short")} {
		if got := orcaDown(t.Context(), listing{err: err}, "acme"); got != "" {
			t.Errorf("with a list ending in %v status says %q", err, got)
		}
	}
}
