//go:build cgo

package upkeep

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// noteTo is a note of acme's to agent on box, sent at second s.
func noteTo(agent, id string, s int64) spec.HeldNote {
	return spec.HeldNote{Project: "acme", Machine: "box", Agent: agent, ID: id, From: "hub", Text: "the text of " + id, At: time.Unix(s, 0).UTC()}
}

// notedSince is acme's database backed up with the notes send-1 to send-3
// untaken, and then written by since and closed.
func notedSince(t *testing.T, since func(ctx context.Context, w *store.Writer) error) (Databases, string) {
	t.Helper()
	dir := isolate.TempDir(t)
	b := Databases{Dirs: paths.Dirs{State: filepath.Join(dir, "state")}, Host: "box"}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.HoldNote(t.Context(), noteTo("builder-2", "send-1", 10)), db.HoldNote(t.Context(), noteTo("builder-2", "send-2", 20)),
		db.HoldNote(t.Context(), noteTo("tester", "send-3", 30))); err != nil {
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

// notesAfter is what waits for acme's agents, each "agent id text", and its
// ledger, once backup is restored.
func notesAfter(t *testing.T, b Databases, backup string) (waits, lines string) {
	t.Helper()
	if _, err := b.Restore(t.Context(), "acme", backup); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	notes, err := db.FleetHeldNotes(t.Context(), "acme", "box")
	if err != nil {
		t.Fatal(err)
	}
	held := make([]string, len(notes))
	for i, n := range notes {
		held[i] = n.Agent + " " + n.ID + " " + n.Text
	}
	var out bytes.Buffer
	if err := db.LedgerAfter(t.Context(), b.Host, 0, &out); err != nil {
		t.Fatal(err)
	}
	return strings.Join(held, ", "), out.String()
}

// The notes that wait after a restore are those that waited before it: one
// taken or withdrawn since the backup is not delivered again, and one sent
// since is not lost.
//
// What it costs when this fails: an agent is told a second time to do what it
// did, or is never told what a person sent it.
func TestARestoreDeliversNoNoteTwiceAndLosesNone(t *testing.T) {
	t.Parallel()
	b, backup := notedSince(t, func(ctx context.Context, w *store.Writer) error {
		at := time.Unix(90, 0).UTC()
		return errors.Join(w.DropNotes(ctx, "acme", "box", "builder-2", spec.LetGo{IDs: []string{"send-1"}, At: at}),
			w.DropNotes(ctx, "acme", "box", "tester", spec.LetGo{IDs: []string{"send-3"}, At: at, Why: "withdrawn by hub"}),
			w.HoldNote(ctx, noteTo("tester", "send-4", 80)))
	})
	waits, lines := notesAfter(t, b, backup)
	if want := "builder-2 send-2 the text of send-2, tester send-4 the text of send-4"; waits != want {
		t.Errorf("waiting after the restore: %s\nwant %s", waits, want)
	}
	if strings.Contains(lines, "not delivered") {
		t.Errorf("the ledger names a note left undelivered, and none is:\n%s", lines)
	}
}

// Where the replaced database can't be read, no note of the backup is
// delivered, and the history names each.
//
// What it costs when this fails: a note delivered twice, or one dropped with
// nothing that says so.
func TestARestoreOverADamagedDatabaseNamesTheNotesItLeaves(t *testing.T) {
	t.Parallel()
	b, backup := notedSince(t, func(context.Context, *store.Writer) error { return nil })
	path, err := b.Dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	waits, lines := notesAfter(t, b, backup)
	if waits != "" {
		t.Errorf("waiting after the restore: %s, want none", waits)
	}
	want := "notes in the backup, not delivered since they may have been by now: send-1 to builder-2 from hub (sent 1970-01-01T00:00:10Z), " +
		"send-2 to builder-2 from hub (sent 1970-01-01T00:00:20Z), send-3 to tester from hub (sent 1970-01-01T00:00:30Z)"
	if !strings.Contains(lines, want) {
		t.Errorf("the ledger does not say %q:\n%s", want, lines)
	}
	if strings.Contains(lines, "the text of") {
		t.Errorf("the ledger holds a note's text:\n%s", lines)
	}
}

// A note sent since the backup is delivered after the restore, though the
// backup holds no timer that would try it again: the round finds it waiting
// and nudges its agent's hook, which is given it at the mark it had, once.
//
// What it costs when this fails: a carried note sits in the inbox until its
// agent's next start, or a session that had it is given it again.
func TestANoteCarriedOverARestoreIsDelivered(t *testing.T) {
	t.Parallel()
	var mark int
	b, backup := notedSince(t, func(ctx context.Context, w *store.Writer) error {
		if err := w.HoldNote(ctx, noteTo("hub", "send-4", 80)); err != nil {
			return err
		}
		held, err := w.HeldNotes(ctx, "acme", "box", "hub")
		if err == nil && len(held) == 1 {
			mark = int(held[0].Seq)
		}
		return err
	})
	if _, err := b.Restore(t.Context(), "acme", backup); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if timers, err := db.HostTimers(t.Context(), "acme", "box"); err != nil || len(timers) != 0 {
		t.Fatalf("the restored database's timers: %+v, %v, want none", timers, err)
	}
	in := inbox.Port{Store: inbox.Rows{Open: func(string, string) (spec.InboxRows, error) { return db, nil },
		Machine: func() string { return "box" }, Now: time.Now}}
	if n, err := in.Pending(b.Dirs.State, "acme", "hub"); err != nil || n != 1 {
		t.Fatalf("the round finds %d waiting for hub, %v, want 1", n, err)
	}
	if err := in.Nudge(t.Context(), b.Dirs.State, "acme", "hub"); err != nil {
		t.Fatal(err)
	}
	given, last, err := in.Store.Held(b.Dirs, "acme", "hub", mark-1)
	if err != nil || len(given) != 1 || given[0].Text != "the text of send-4" || last != mark {
		t.Errorf("the hook is given %+v up to %d, %v, want send-4 at its mark %d", given, last, err, mark)
	}
	if err := in.Store.TakeTo(t.Context(), b.Dirs, "acme", "hub", last); err != nil {
		t.Fatal(err)
	}
	if n, err := in.Pending(b.Dirs.State, "acme", "hub"); err != nil || n != 0 {
		t.Errorf("%d still wait once the hook took it, %v, want none", n, err)
	}
}
