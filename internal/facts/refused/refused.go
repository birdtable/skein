// Package refused keeps the writes skein-database refused, which are not
// sent again, so that doctor and status can name them from any process: the
// newest, in one file of the machine's state.
package refused

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	file = "refused-writes"
	// kept is how many are kept, the newest, and shownFor how long one is
	// shown.
	kept     = 100
	shownFor = 24 * time.Hour
	// wait is the longest a write waits for another's to be kept.
	wait = 5 * time.Second
)

// A Write is one refused write: the database, the write's name and the
// database's reason.
type Write struct {
	Database string    `json:"database"`
	Name     string    `json:"name"`
	Why      string    `json:"why"`
	At       time.Time `json:"at"`
}

func path(state string) string { return filepath.Join(state, paths.MachineScope, file) }

// Keep adds w, its reason redacted, to those kept under state.
func Keep(ctx context.Context, state string, w Write) error {
	if state == "" {
		return errors.New("no state folder to keep the refused write in")
	}
	p := path(state)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	l, err := lock.Wait(ctx, p+".lock", "")
	if err != nil {
		return err
	}
	defer func() { _ = l.Release() }() //nolint:errcheck // a lock not let go is let go as the process ends
	all, err := read(state)
	if err != nil {
		return err
	}
	w.Why = redact.Shapes().String(w.Why)
	all = append(all, w)
	b, err := json.Marshal(all[max(0, len(all)-kept):])
	if err != nil {
		return err
	}
	return write.File(p, b, write.Mode(0o600))
}

func read(state string) ([]Write, error) {
	b, err := os.ReadFile(path(state))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []Write
	return all, json.Unmarshal(b, &all)
}

// Said is the writes refused in the day before now by any of databases, all
// where none is named, in one line; "" for none.
func Said(state string, now time.Time, databases ...string) (string, error) {
	if state == "" {
		return "", nil
	}
	all, err := read(state)
	all = slices.DeleteFunc(all, func(w Write) bool {
		return now.Sub(w.At) >= shownFor || len(databases) > 0 && !slices.Contains(databases, w.Database)
	})
	if err != nil || len(all) == 0 {
		return "", err
	}
	n := "1 write was"
	if len(all) > 1 {
		n = fmt.Sprintf("%d writes were", len(all))
	}
	last := all[len(all)-1]
	return fmt.Sprintf("%s refused by %s and will not be sent again; the newest at %s: %s to the %s database: %s",
		n, spec.DatabaseTitle, last.At.UTC().Format("15:04Z"), last.Name, last.Database, last.Why), nil
}
