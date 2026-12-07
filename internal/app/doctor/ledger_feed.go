package doctor

import (
	"cmp"
	"context"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/registry"
)

// FeedLedgers feeds every registered project's ledger to store, and says
// whether it read them.
func FeedLedgers(ctx context.Context, d paths.Dirs, store ledger.Store) string {
	ps, err := registry.Projects(d)
	for _, p := range ps {
		if p.Formation != nil {
			err = cmp.Or(err, ledger.Feed(ctx, store, d, p.Formation.Project))
		}
	}
	if err != nil {
		return "the ledger not read: " + err.Error()
	}
	return "the ledger read"
}
