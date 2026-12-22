package claude

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/tooling/twofleets"
)

// Two fleets worked for by one process each have their own claude started, in
// their own environment and folder.
//
// What it costs when this fails: one fleet's sessions are read in another's config home, signed in as its account.
func TestTwoFleetsEachRunTheirOwn(t *testing.T) { //nolint:paralleltest // serial: it sets variables of the process
	twofleets.Check(t, "SKEIN_CLAUDE", func(ctx context.Context) ([]byte, error) { return Exec(ctx, Call{Args: []string{"--version"}}) })
}
