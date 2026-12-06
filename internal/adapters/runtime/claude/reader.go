package claude

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SessionFiles is the spec.SessionFiles the view calls, which cmd/skein hands
// in.
type SessionFiles struct{}

var _ spec.SessionFiles = SessionFiles{}

// EnvHome is the package's EnvHome.
func (SessionFiles) EnvHome(home string) (spec.Home, error) { return EnvHome(home) }

// HomesOf is the package's HomesOf.
func (SessionFiles) HomesOf(found []spec.ConfigHome) (homes []spec.Home, unread []string) {
	return HomesOf(found)
}

// Lister is a Lister's List.
func (SessionFiles) Lister(alive spec.Liveness, homes func() []spec.Home, ttl time.Duration) func(context.Context) spec.SessionListing {
	return (&Lister{Alive: alive, Homes: homes, TTL: ttl}).List
}

// Records is the Records of the folder dir.
func (SessionFiles) Records(ctx context.Context, dir string) ([]spec.SessionRead, error) {
	return Records{Dir: dir}.Sessions(ctx)
}

// Untrusted is the package's Untrusted.
func (SessionFiles) Untrusted(ctx context.Context, git spec.Git, homes []spec.Home, dir string) string {
	return Untrusted(ctx, git, homes, dir)
}
