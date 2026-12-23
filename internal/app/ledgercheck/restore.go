package ledgercheck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Named is the backup of database a person named: the file in folder of that
// name, or of that path, whether or not it is the newest. Newest answers for
// no name.
func Named(ctx context.Context, engine spec.EngineBackups, database, of, folder, named string) (spec.DatabaseBackup, error) {
	last, err := Newest(ctx, engine, database, of, folder, "")
	if err != nil || named == "" || named == last.Path || named == filepath.Base(last.Path) {
		return last, err
	}
	taken, ours := spec.BackupTaken(database, filepath.Base(named))
	path := filepath.Join(folder, filepath.Base(named))
	info, err := os.Lstat(path)
	if !ours || err != nil || !info.Mode().IsRegular() || (named != filepath.Base(named) && filepath.Clean(named) != path) {
		return spec.DatabaseBackup{}, fmt.Errorf("no backup of %s in %s is named %s", of, folder, named)
	}
	return spec.DatabaseBackup{Database: database, Path: path, Taken: taken}, nil
}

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
