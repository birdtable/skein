package tmux

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/tooling/twofleets"
)

// Two fleets worked for by one process each have their own tmux started, in
// their own environment and folder.
//
// What it costs when this fails: one fleet's agents are started, stopped or read on another's host.
func TestTwoFleetsEachRunTheirOwn(t *testing.T) { //nolint:paralleltest // serial: it sets variables of the process
	twofleets.Check(t, "SKEIN_TMUX", func(ctx context.Context) ([]byte, error) { return Exec(ctx, []string{"tmux", "list-sessions"}) })
}

// A session's start, which runs detached (startServer), is made in its own
// fleet's environment and folder too.
//
// What it costs when this fails: an agent of one fleet starts with another
// fleet's settings and logins.
func TestTwoFleetsEachStartTheirOwnSessions(t *testing.T) { //nolint:paralleltest // serial: it sets variables of the process
	twofleets.Check(t, "SKEIN_TMUX", func(ctx context.Context) ([]byte, error) {
		return Exec(ctx, []string{"tmux", "new-session", "-d", "-s", "acme_hub", "--", "claude"})
	})
}
