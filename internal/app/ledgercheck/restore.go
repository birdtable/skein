package ledgercheck

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Newest is the backup a restore is made from: database's newest in folder,
// which must be named where named is not "". of is what the database is
// called, as the error says it.
func Newest(ctx context.Context, engine spec.EngineBackups, database, of, folder, named string) (spec.DatabaseBackup, error) {
	var none spec.DatabaseBackup
	last, err := engine.Last(ctx, folder)
	if errors.Is(err, spec.ErrEngineDown) {
		return none, fmt.Errorf("skein-engine does not answer, and its databases are open to it alone, so nothing is restored: %w", err)
	}
	if err != nil {
		return none, fmt.Errorf("what %s holds could not be read: %w", folder, err)
	}
	i := slices.IndexFunc(last, func(b spec.DatabaseBackup) bool { return b.Database == database })
	switch {
	case i < 0:
		return none, fmt.Errorf("skein-engine does not have %s open, so it is not restored", of)
	case last[i].Error != "":
		return none, fmt.Errorf("the backups of %s could not be read: %s", of, last[i].Error)
	case last[i].Path == "":
		return none, fmt.Errorf("no backup of %s is in %s", of, folder)
	case named != "" && named != last[i].Path:
		return none, fmt.Errorf("%s is not the newest backup of %s any more: read the plan again", named, of)
	}
	return last[i], nil
}
