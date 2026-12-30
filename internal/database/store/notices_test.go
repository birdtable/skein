//go:build cgo

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// openNotices is a fleet's writer in a folder of the test's own, closed
// when the test ends.
func openNotices(t *testing.T) *Writer {
	t.Helper()
	w, err := OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	return w
}

// A fleet's database keeps the notices' contract, the one the fake keeps,
// so the decision proved against the fake is what runs on the database.
//
// What it costs when this fails: a key the database does not hold lets an
// ask be told twice, or a row the fake keeps is lost on the way to disk.
func TestAFleetsDatabaseKeepsTheNoticesContract(t *testing.T) {
	t.Parallel()
	contract.Notices(t, func(t *testing.T) spec.Notices {
		t.Helper()
		return openNotices(t)
	})
}

// A notice's line and its last failure are redacted before they are
// written, by Add and by Put: what a finding or a channel's error held of
// a secret never reaches the database.
//
// What it costs when this fails: a token in a stalled agent's last line, or
// in a channel's error, is kept on disk for as long as the fleet is.
func TestANoticesLineAndFailureAreRedactedBeforeTheyAreWritten(t *testing.T) {
	t.Parallel()
	w, ctx := openNotices(t), t.Context()
	secret := "ghp_" + strings.Repeat("a", 36)
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	n := spec.Notice{Project: "acme", Ask: "builder-2|stalled", Step: 1, Channel: "push", To: "operator", Kind: "info",
		Agent: "builder-2", Text: "builder-2 stalled on " + secret, State: spec.NoticeFailed, Due: at, Created: at,
		Attempts: 1, Err: "the channel refused " + secret}
	if err := w.AddNotice(ctx, n); err != nil {
		t.Fatal(err)
	}
	n.Err, n.Attempts = "again: "+secret, 2
	if err := w.PutNotice(ctx, n); err != nil {
		t.Fatal(err)
	}
	var line, last string
	if err := w.s.db.QueryRowContext(ctx, `SELECT line, last_error FROM notices WHERE ask = ?`, n.Ask).Scan(&line, &last); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(line, secret) || strings.Contains(last, secret) || !strings.HasPrefix(line, "builder-2 stalled on") || !strings.HasPrefix(last, "again:") {
		t.Errorf("written: line %q, last_error %q", line, last)
	}
}
