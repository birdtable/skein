package superset

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/tooling/twofleets"
)

// Two fleets worked for by one process each have their own superset started, in
// their own environment and folder.
//
// What it costs when this fails: one fleet's agents are started, stopped or read on another's host.
func TestTwoFleetsEachRunTheirOwn(t *testing.T) { //nolint:paralleltest // serial: it sets variables of the process
	twofleets.Check(t, "SKEIN_SUPERSET", func(ctx context.Context) ([]byte, error) {
		return Exec(ctx, []string{"superset", "workspaces", "list"})
	})
}
