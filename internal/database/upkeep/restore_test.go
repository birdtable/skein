//go:build cgo

package upkeep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: a restored record that reads as if nothing
// were missing, or whose chain no longer checks.
func TestARestoreWritesTheGapOnTheChain(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	b := Databases{Dirs: paths.Dirs{State: filepath.Join(dir, "state")}, Host: "box"}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	machine := b.Host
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
	backup, err := store.BackupInto(t.Context(), db, filepath.Join(dir, "backups"), "fleet-acme", time.Unix(60, 0), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Restore(t.Context(), "acme", backup); err != nil {
		t.Fatal(err)
	}
	again, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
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
	b := Databases{Dirs: paths.Dirs{State: filepath.Join(dir, "state")}, Host: "box"}
	folder := filepath.Join(dir, "backups")
	made := map[string]string{}
	for _, name := range []string{"acme", "tidy"} {
		db, err := store.OpenFleetWriter(t.Context(), b.Dirs, name)
		if err != nil {
			t.Fatal(err)
		}
		if made[name], err = store.BackupInto(t.Context(), db, folder, "fleet-"+name, time.Now(), 1); err != nil {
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
	b := Databases{Dirs: paths.Dirs{State: filepath.Join(dir, "state")}, Host: "box"}
	folder := filepath.Join(dir, "backups")
	machine, err := store.OpenMachineWriter(t.Context(), b.Dirs)
	if err != nil {
		t.Fatal(err)
	}
	fleet, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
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
	again, err := store.OpenMachineWriter(t.Context(), b.Dirs)
	if err != nil {
		t.Fatalf("the restored database does not open: %v", err)
	}
	if err := again.Close(); err != nil {
		t.Error(err)
	}
}

// A backup ordered while 1,000 writes go on restores to one whole state: every
// line written before it was taken, none missing in between, and the gap.
//
// What it costs when this fails: a backup of a fleet at work, the only kind
// there is, brings back a history with holes in it.
func TestABackupTakenWhileWritesGoOnRestoresWhole(t *testing.T) {
	t.Parallel()
	const writes, before = 1_000, 100
	dir := isolate.TempDir(t)
	b := Databases{Dirs: paths.Dirs{State: filepath.Join(dir, "state")}, Host: "box"}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	begun, written := make(chan struct{}), make(chan error, 1)
	go func() {
		for i := range writes {
			if i == before {
				close(begun)
			}
			line, err := json.Marshal(ledger.Line{Machine: "box", Project: "acme", At: time.Unix(int64(i), 0).UTC(), Action: ledger.Started})
			if err == nil {
				err = db.RecordLine(context.WithoutCancel(t.Context()), "acme", line)
			}
			if err != nil {
				written <- err
				return
			}
		}
		written <- nil
	}()
	select {
	case <-begun:
	case err := <-written:
		t.Fatal(err)
	}
	a, _ := ordered(t, &Keeper{Disk: b, Host: b.Host}, "fleet-acme", "Backup", opening{db: db}, filepath.Join(dir, "backups"), 1)
	if err := errors.Join(<-written, db.Close()); err != nil {
		t.Fatal(err)
	}
	made := resultOf[spec.DatabaseBackup](t, a)
	if made.Error != "" {
		t.Fatal(made.Error)
	}
	if _, err := b.Restore(t.Context(), "acme", made.Path); err != nil {
		t.Fatal(err)
	}
	again, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	var out bytes.Buffer
	if err := again.LedgerAfter(t.Context(), b.Host, 0, &out); err != nil {
		t.Fatal(err)
	}
	report, err := ledger.Verify(bytes.NewReader(out.Bytes()))
	if err != nil || report.First != nil {
		t.Fatalf("the restored chain: %+v, %v", report, err)
	}
	t.Logf("%d of %d lines were in the backup", report.Lines-1, writes)
	if report.Lines < before+1 || report.Lines > writes+1 {
		t.Errorf("the restored history has %d lines, want the %d written before the backup at least, and the gap", report.Lines, before)
	}
}
