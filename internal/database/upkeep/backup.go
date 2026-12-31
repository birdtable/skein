//go:build cgo

package upkeep

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/birdtable/skein/internal/database/store"
)

// Copy backs db up into folder under name, keeping the newest keep.
func (Databases) Copy(ctx context.Context, db io.Closer, folder, name string, keep int) (string, error) {
	b, ok := db.(store.Backer)
	if !ok {
		return "", fmt.Errorf("%s's database is of a kind that is not backed up", name)
	}
	return store.BackupInto(ctx, b, folder, name, time.Now(), keep)
}

// Last is the newest backup of name in folder and when it was taken, both
// zero where there is none, or no folder yet.
func (Databases) Last(folder, name string) (string, time.Time, error) {
	found, err := store.Backups(folder, name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(found) == 0) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, err
	}
	return found[0].Path, found[0].At, nil
}
