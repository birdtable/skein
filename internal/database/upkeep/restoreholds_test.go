//go:build cgo

package upkeep

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// heldSince is acme's database backed up with one agent stopped, and then
// written by since and closed; it answers the databases and the backup.
func heldSince(t *testing.T, since func(ctx context.Context, w *store.Writer) error) (Databases, string) {
	t.Helper()
	dir := isolate.TempDir(t)
	b := Databases{Dirs: paths.Dirs{State: filepath.Join(dir, "state")}, Host: "box"}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	before := spec.StopHold{Project: "acme", Agent: "tester", By: "hub", At: time.Unix(30, 0).UTC()}
	if err := db.PutHolds(t.Context(), []spec.StopHold{before}, true); err != nil {
		t.Fatal(err)
	}
	backup, err := store.BackupInto(t.Context(), db, filepath.Join(dir, "backups"), "fleet-acme", time.Unix(60, 0), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(since(t.Context(), db), db.Close()); err != nil {
		t.Fatal(err)
	}
	return b, backup
}

// heldAfter is what holds acme's agents, each "agent by reason", and its
// ledger, once backup is restored.
func heldAfter(t *testing.T, b Databases, backup string) (held []string, lines string) {
	t.Helper()
	if _, err := b.Restore(t.Context(), "acme", backup); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	got, err := db.Holds(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range got {
		held = append(held, strings.TrimSpace(h.Agent+" "+h.By+" "+h.Reason))
	}
	var out bytes.Buffer
	if err := db.LedgerAfter(t.Context(), b.Host, 0, &out); err != nil {
		t.Fatal(err)
	}
	return held, out.String()
}

// An agent stopped after the backup is still stopped in the restored
// database, and one stopped in the backup stays so, whatever held it since.
//
// What it costs when this fails: a restore starts an agent a person stopped.
func TestARestoreKeepsAnAgentStoppedSinceTheBackup(t *testing.T) {
	t.Parallel()
	b, backup := heldSince(t, func(ctx context.Context, w *store.Writer) error {
		return w.PutHolds(ctx, []spec.StopHold{
			{Project: "acme", Agent: "builder-2", By: "ana", At: time.Unix(90, 0).UTC()},
			{Project: "acme", Agent: "tester", By: "skein", At: time.Unix(90, 0).UTC(), Reason: "asleep"},
		}, true)
	})
	held, lines := heldAfter(t, b, backup)
	if got, want := strings.Join(held, ", "), "builder-2 ana, tester hub"; got != want {
		t.Errorf("held after the restore: %s, want %s", got, want)
	}
	if want := "still kept from starting, as in the replaced database: builder-2, tester"; !strings.Contains(lines, want) {
		t.Errorf("the ledger does not say %q:\n%s", want, lines)
	}
}

// Where the replaced database can't be read the restore goes on, and its
// line says that the stops made since are unread.
//
// What it costs when this fails: a damaged database that can't be restored,
// or an agent that starts again with nothing that says why.
func TestARestoreOverADamagedDatabaseSaysTheStopsAreUnread(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(path string) error{
		"damaged": func(path string) error { return os.WriteFile(path, []byte("damaged"), 0o600) },
		"missing": os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, backup := heldSince(t, func(context.Context, *store.Writer) error { return nil })
			path, err := b.Dirs.FleetDatabase("acme")
			if err != nil {
				t.Fatal(err)
			}
			if err := damage(path); err != nil {
				t.Fatal(err)
			}
			held, lines := heldAfter(t, b, backup)
			if got := strings.Join(held, ", "); got != "tester hub" {
				t.Errorf("held after the restore: %s, want the backup's own", got)
			}
			if !strings.Contains(lines, "the agents stopped since are unread") {
				t.Errorf("the ledger does not say the stops are unread:\n%s", lines)
			}
		})
	}
}

// An approval the backup holds is not in the restored database: it may be
// spent since, and only the giver knows. The other copies stay, and the
// history says what was taken out after its gap.
//
// What it costs when this fails: a restore hands a spent approval back, to be
// spent a second time.
func TestARestoreHandsNoApprovalBack(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	b := Databases{Dirs: paths.Dirs{State: filepath.Join(dir, "state")}, Host: "box"}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(30, 0).UTC()
	limits := []spec.GivenLimit{{Name: "cap", Amount: 3, At: at}}
	if err := db.PutGiven(t.Context(), "acme", "box", spec.Given{
		Limits: limits, Approvals: []spec.GivenApproval{{Decision: "d-1", Outcome: "approve", BoundTo: "abc123", At: at}},
	}); err != nil {
		t.Fatal(err)
	}
	backup, err := store.BackupInto(t.Context(), db, filepath.Join(dir, "backups"), "fleet-acme", time.Unix(60, 0), 1)
	if err != nil {
		t.Fatal(err)
	}
	spent := spec.Given{Approvals: []spec.GivenApproval{}}
	if err := errors.Join(db.PutGiven(t.Context(), "acme", "box", spent), db.Close()); err != nil {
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
	got, err := again.LastGiven(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Approvals) != 0 || !slices.Equal(got.Limits, limits) {
		t.Errorf("the restored database was given %+v, want the limits alone", got)
	}
	var lines bytes.Buffer
	if err := again.LedgerAfter(t.Context(), b.Host, 0, &lines); err != nil {
		t.Fatal(err)
	}
	gap, cleared := strings.Index(lines.String(), `"gap"`), strings.Index(lines.String(), "approvals 0")
	if gap < 0 || cleared < gap {
		t.Errorf("the ledger does not say the approvals went after its gap:\n%s", lines.String())
	}
}
