package spec

import (
	"context"
	"time"
)

// A RunLists is a forge that reads many CI runs in one call. It only reads.
//
//nolint:iface // a forge that can also list runs: the callers ask a spec.Forge for it
type RunLists interface {
	// RunList is one page of the CI runs of repo, owner/name, newest first:
	// those made from from to to, or its newest where both are zero. A page
	// holds a hundred, so a run that is not on it is unread, never gone.
	RunList(ctx context.Context, repo string, from, to time.Time) ([]CIRun, error)
}
