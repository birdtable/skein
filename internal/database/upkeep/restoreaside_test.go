//go:build cgo

package upkeep

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What the backup still had to do is not left to do in the restored
// database, whichever state it was in and whichever machine held it, and the
// history names each: its agent, and since when it was queued.
//
// What it costs when this fails: status shows and counts agents as waiting
// that wait for nothing, or what was queued goes with nothing that says so.
func TestARestoreSetsAsideWhatTheBackupStillHadToDo(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	b := Databases{Dirs: paths.Dirs{State: filepath.Join(dir, "state")}, Host: "box"}
	db, err := store.OpenFleetWriter(t.Context(), b.Dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	at := func(s int64) time.Time { return time.Unix(s, 0).UTC() }
	var failed []error
	for _, q := range []spec.Queued{
		{Seq: 1, Action: spec.QueueStart, Agent: "builder-1", State: spec.QueueDone, CreatedAt: at(10)},
		{Seq: 2, Action: spec.QueueStart, Agent: "builder-2", State: spec.QueueWaiting, CreatedAt: at(20)},
		{Seq: 3, Action: "send", Agent: "hub", State: "sent", CreatedAt: at(30)},
		{Seq: 4, Action: spec.QueueStart, Agent: "tester", State: spec.QueueWaiting, CreatedAt: at(40)},
	} {
		q.Project = "acme"
		failed = append(failed, db.PutQueued(t.Context(), q))
	}
	failed = append(failed, db.HoldQueued(t.Context(), "acme", "tester", "box"))
	for agent, machine := range map[string]string{"tester": "box", "builder-3": "far"} {
		failed = append(failed, db.HoldStart(t.Context(), spec.HostQueued{Project: "acme", Machine: machine, Agent: agent,
			WaitsFor: spec.WaitsForPlace, Reason: "the cap is full", Since: at(50)}))
	}
	if err := errors.Join(failed...); err != nil {
		t.Fatal(err)
	}
	backup, err := store.BackupInto(t.Context(), db, filepath.Join(dir, "backups"), "fleet-acme", at(60), 1)
	if err := errors.Join(err, db.Close()); err != nil {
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
	if left, err := again.Queued(t.Context(), "acme"); err != nil || len(left) != 0 {
		t.Errorf("still queued after the restore: %+v, %v", left, err)
	}
	for _, machine := range []string{"box", "far"} {
		if left, err := again.HeldStarts(t.Context(), "acme", machine); err != nil || len(left) != 0 {
			t.Errorf("%s still holds after the restore: %+v, %v", machine, left, err)
		}
	}
	var lines bytes.Buffer
	if err := again.LedgerAfter(t.Context(), b.Host, 0, &lines); err != nil {
		t.Fatal(err)
	}
	want := "queued in the backup and set aside, not done: start builder-2 (queued 1970-01-01T00:00:20Z), send hub (queued 1970-01-01T00:00:30Z), " +
		`start tester (queued 1970-01-01T00:00:40Z), start builder-3 (queued 1970-01-01T00:00:50Z)"`
	if !strings.Contains(lines.String(), want) {
		t.Errorf("the ledger does not say %q:\n%s", want, lines.String())
	}
}
