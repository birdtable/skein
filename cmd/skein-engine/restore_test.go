//go:build cgo

package main

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: a restored record that reads as if nothing
// were missing, or whose chain no longer checks.
func TestARestoreWritesTheGapOnTheChain(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	b := databases{dirs: paths.Dirs{State: filepath.Join(dir, "state")}}
	db, err := b.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	machine := event.LocalMachine()
	first, err := ledger.Seal(ledger.Genesis, ledger.Line{Schema: ledger.Schema, Machine: machine, Seq: 1, At: time.Unix(1, 0).UTC(), Action: ledger.Started})
	if err != nil {
		t.Fatal(err)
	}
	line, err := first.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Append(t.Context(), line); err != nil {
		t.Fatal(err)
	}
	w, ok := db.(store.Backer)
	if !ok {
		t.Fatalf("a fleet's database %T is not backed up", db)
	}
	backup, err := store.BackupInto(t.Context(), w, filepath.Join(dir, "backups"), "fleet-acme", time.Unix(60, 0), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Restore(t.Context(), "acme", backup); err != nil {
		t.Fatal(err)
	}
	again, err := b.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	var out bytes.Buffer
	if err := again.LedgerAfter(t.Context(), machine, 0, &out); err != nil {
		t.Fatal(err)
	}
	report, err := ledger.Verify(bytes.NewReader(out.Bytes()))
	if err != nil || report.Lines != 2 || report.First != nil {
		t.Fatalf("the restored chain: %+v, %v", report, err)
	}
	for _, want := range []string{`"action":"gap"`, "restored from the backup of 1970-01-01T00:01:00Z"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the ledger does not say %s:\n%s", want, out.String())
		}
	}
}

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

// What it costs when this fails: a fleet's record, or a stray file, put in the
// place of the machine's database.
func TestTheMachinesDatabaseIsRestoredOnlyFromItsOwnBackup(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	b := databases{dirs: paths.Dirs{State: filepath.Join(dir, "state")}}
	folder := filepath.Join(dir, "backups")
	machine, err := b.Machine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	fleet, err := b.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	made := map[string]string{}
	for name, db := range map[string]io.Closer{"machine": machine, "fleet-acme": fleet} {
		w, ok := db.(store.Backer)
		if !ok {
			t.Fatalf("%s's database %T is not backed up", name, db)
		}
		if made[name], err = store.BackupInto(t.Context(), w, folder, name, time.Now(), 1); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Restore(t.Context(), "", made["fleet-acme"]); err == nil || !strings.Contains(err.Error(), "no backup of the machine") {
		t.Errorf("from a fleet's backup: %v", err)
	}
	if kept, err := b.Restore(t.Context(), "", made["machine"]); err != nil || kept == "" {
		t.Errorf("from its own: %q, %v", kept, err)
	}
	again, err := b.Machine(t.Context())
	if err != nil {
		t.Fatalf("the restored database does not open: %v", err)
	}
	if err := again.Close(); err != nil {
		t.Error(err)
	}
}
