//go:build cgo

package store

import (
	"strings"
	"testing"
)

// A database's used bytes are its rows' blocks: they grow as rows are
// written and fall once a delete is checkpointed, where the file's size
// falls only when it is compacted, so the size limit's steps know when to
// stop.
//
// What it costs when this fails: the size limit deletes every row a sweep
// may, step after step, waiting on a file that only compaction shrinks.
func TestADatabasesUsedBytesFallWhenADeleteIsCheckpointed(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	empty, err := w.UsedBytes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src, native) SELECT 'e' || i, now(), 'engine', 'skein', ? || i FROM range(20000) t(i)`, strings.Repeat("x", 400))
	sqlExec(t, w, `CHECKPOINT`)
	full, err := w.UsedBytes(t.Context())
	if err != nil || full <= empty {
		t.Fatalf("20,000 rows written: %d used bytes (%v), from %d empty", full, err, empty)
	}
	sqlExec(t, w, `DELETE FROM events`)
	sqlExec(t, w, `CHECKPOINT`)
	if after, err := w.UsedBytes(t.Context()); err != nil || after >= full {
		t.Errorf("after the delete and a checkpoint: %d used bytes (%v), want under %d", after, err, full)
	}
}
