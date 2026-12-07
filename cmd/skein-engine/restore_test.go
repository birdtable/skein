//go:build cgo

package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: one fleet's record put in another's place.
func TestAFleetIsRestoredOnlyFromItsOwnBackup(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	b := databases{dirs: paths.Dirs{State: filepath.Join(dir, "state")}}
	folder := filepath.Join(dir, "backups")
	made := map[string]string{}
	for _, name := range []string{"acme", "tidy"} {
		db, err := b.Fleet(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		w, ok := db.(store.Backer)
		if !ok {
			t.Fatalf("a fleet's database %T is not backed up", db)
		}
		if made[name], err = store.BackupInto(t.Context(), w, folder, "fleet-"+name, time.Now(), 1); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Restore(t.Context(), "acme", made["tidy"]); err == nil || !strings.Contains(err.Error(), "no backup of the fleet acme") {
		t.Errorf("from another fleet's backup: %v", err)
	}
	if kept, err := b.Restore(t.Context(), "acme", made["acme"]); err != nil || kept == "" {
		t.Errorf("from its own: %q, %v", kept, err)
	}
}
