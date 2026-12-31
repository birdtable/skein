//go:build cgo

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// With no Engine, what a person's commands ask is answered by this program:
// every database backed up, its newest backup named, a damaged fleet put back
// beside a machine's that is whole, its ledger read and its export made.
//
// What it costs when this fails: the only way to a backup or out of a damaged
// database goes through an Engine that may be what is broken.
func TestTheCommandsNeedNoEngine(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	file, err := h.dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	made, err := store.OpenWriter(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	if err := made.Close(); err != nil {
		t.Fatal(err)
	}
	all := databaseclient.Databases{Dirs: h.dirs, Program: databaseclient.At(h.dirs.State)}
	folder := filepath.Join(filepath.Dir(h.dirs.State), "backups")
	if held, err := all.Held(t.Context()); err != nil || len(held.Fleets) != 1 || held.Fleets[0].Name != "acme" {
		t.Errorf("with no program running, the fleets are %+v, %v, want acme", held.Fleets, err)
	}
	if got, err := all.Last(t.Context(), folder); !errors.Is(err, spec.ErrDatabaseDown) {
		t.Errorf("with no program running, the newest backups are %+v, %v, want that it is down", got, err)
	}

	all.Program, _ = up(t, h.starter(t))
	backups, err := all.Backup(t.Context(), folder, 1)
	if err != nil || len(backups) != 2 || backups[0].Database != "machine" || backups[1].Database != "fleet-acme" || backups[0].Error+backups[1].Error != "" {
		t.Fatalf("the backups are %+v, %v, want the machine's and acme's", backups, err)
	}
	if _, err := all.Restore(t.Context(), "acme", backups[1].Path); err != nil { // it closes the file
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Repeat("not a database\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	last, err := all.Last(t.Context(), folder)
	if err != nil || len(last) != 2 || last[1].Path != backups[1].Path {
		t.Errorf("the newest backups are %+v, %v, want the damaged fleet's too", last, err)
	}
	if kept, err := all.Restore(t.Context(), "acme", backups[1].Path); err != nil || kept == "" {
		t.Fatalf("the restore kept %q, %v", kept, err)
	}

	var whole, gap, none bytes.Buffer
	if err := all.Ledger(t.Context(), "acme", "", &whole); err != nil || !strings.Contains(whole.String(), ledger.Gap) {
		t.Errorf("acme's ledger is %s, %v, want the restore's gap", &whole, err)
	}
	if err := all.LedgerPicked(t.Context(), "acme", "", spec.LedgerPick{Actions: []string{ledger.Gap}}, &gap); err != nil || gap.String() != whole.String() {
		t.Errorf("its gaps alone are %s, %v, want %s", &gap, err, &whole)
	}
	if err := all.Ledger(t.Context(), "tidy", "", &none); err != nil || none.Len() != 0 {
		t.Errorf("a fleet with no database has the ledger %s, %v", &none, err)
	}
	if made, err := all.Export(t.Context(), "acme", "first"); err != nil || len(made.Tables) == 0 {
		t.Errorf("the export is %+v, %v, want its tables", made, err)
	}
}

// A database that can't be backed up is named with its reason, and the others
// are backed up all the same.
//
// What it costs when this fails: one damaged fleet leaves the machine with no
// backup at all.
func TestADamagedFleetStopsNoOtherBackup(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	file, err := h.dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Repeat("not a database\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	p, _ := up(t, h.starter(t))
	got, err := databaseclient.Databases{Dirs: h.dirs, Program: p}.Backup(t.Context(), filepath.Join(filepath.Dir(h.dirs.State), "backups"), 1)
	if err != nil || len(got) != 2 || got[0].Path == "" || got[0].Error != "" || got[1].Database != "fleet-acme" || got[1].Error == "" {
		t.Errorf("the backups are %+v, %v, want the machine's made and acme's named with why", got, err)
	}
}
