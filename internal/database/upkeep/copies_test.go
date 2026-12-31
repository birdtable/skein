package upkeep

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A backup copies each held database in its program's order, and one that
// fails stops none of the others.
//
// What it costs when this fails: one full disk or broken database, and the
// fleets after it have no backup with nothing saying so.
func TestABackupCopiesEveryDatabaseAndSaysWhichFailed(t *testing.T) {
	t.Parallel()
	k := &Keeper{Disk: disk{bad: "fleet-acme"}}
	got := k.Backup(t.Context(), named("machine", "fleet-acme", "fleet-tidy"), "/b", 2)
	want := []spec.DatabaseBackup{{Database: "machine", Path: "/b/machine"}, {Database: "fleet-acme", Error: "no room"}, {Database: "fleet-tidy", Path: "/b/fleet-tidy"}}
	if !slices.Equal(got, want) {
		t.Errorf("Backup: %+v, want %+v", got, want)
	}
}

// A Keeper with no Disk says for each database that it makes no backup, and
// refuses a restore and an export.
//
// What it costs when this fails: a build with no database answers a backup
// that was never made, or falls over the ask.
func TestAKeeperWithNoDiskCopiesNothing(t *testing.T) {
	t.Parallel()
	k, h := &Keeper{}, named("machine", "fleet-acme")
	for _, got := range [][]spec.DatabaseBackup{k.Backup(t.Context(), h, "/b", 1), k.Last(h, "/b")} {
		if len(got) != 2 || !strings.Contains(got[0].Error, "makes no backup") || !strings.Contains(got[1].Error, "makes no backup") {
			t.Errorf("answered %+v, want each database refused", got)
		}
	}
	if _, err := k.Restore(t.Context(), "acme", "/b/fleet-acme"); err == nil {
		t.Error("it answered a restore")
	}
	if _, err := k.Export(t.Context(), nil, "acme", "first"); err == nil {
		t.Error("it answered an export")
	}
}

// exportDisk is a Disk whose export answers two tables of three rows in all,
// or fails once whoever asked has gone.
type exportDisk struct{ Disk }

func (exportDisk) Export(ctx context.Context, _ io.Closer, name string) (spec.EngineExported, error) {
	if err := ctx.Err(); err != nil {
		return spec.EngineExported{}, err
	}
	return spec.EngineExported{Folder: "copy-" + name, Tables: []spec.ExportedTable{{Name: "events", Rows: 2}, {Name: "facts", Rows: 1}}}, nil
}

// An export leaves one line in its fleet's history, with its tables, rows
// and folder; so does one that failed, though whoever asked has gone.
//
// What it costs when this fails: a fleet's whole record was copied out, and
// its history does not say when or to where.
func TestAnExportLeavesALedgerLine(t *testing.T) {
	t.Parallel()
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	for _, c := range []struct {
		name string
		ctx  context.Context //nolint:containedctx // a case's own: one is over before the export begins
		err  error
		want string
	}{
		{"made", t.Context(), nil, "2 tables, 3 rows, to copy-first"},
		{"failed", gone, context.Canceled, "not exported: context canceled"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var lines []ledger.Line
			k := &Keeper{Disk: exportDisk{}, Host: "box"}
			if _, err := k.Export(c.ctx, chainDB{&lines}, "acme", "first"); !errors.Is(err, c.err) {
				t.Fatalf("Export: %v, want %v", err, c.err)
			}
			if len(lines) != 1 {
				t.Fatalf("%d lines, want 1: %+v", len(lines), lines)
			}
			if l := lines[0]; l.Action != ledger.Exported || l.Project != "acme" || l.Machine != "box" || l.By != "engine" || l.Reason != c.want {
				t.Errorf("the line is %+v, want %q", l, c.want)
			}
		})
	}
}

// An export whose line the history does not take is still answered, and the
// Engine's log says the line is missing.
//
// What it costs when this fails: a person is told an export failed whose
// files are whole, or nobody learns that the history lacks it.
func TestAnExportStandsWhereItsLineIsNotKept(t *testing.T) {
	t.Parallel()
	var said []string
	k := &Keeper{Disk: exportDisk{}, Say: func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }}
	got, err := k.Export(t.Context(), io.NopCloser(nil), "acme", "first")
	if err != nil || got.Folder != "copy-first" {
		t.Errorf("Export: %+v, %v", got, err)
	}
	if len(said) != 1 || !strings.Contains(said[0], "acme's history does not say what its export did") {
		t.Errorf("said %q", said)
	}
}
