//go:build cgo

package store

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// An ask of the ledger past its newest line reads only the ledger, and joins
// no payload to it: with content gone it still answers, empty, where an ask
// with a line to send reads its payload and so fails. A few lines, their
// payloads read by digest, are the same bytes as the same lines of a longer
// read, which joins them, and that reads whole, in order.
//
// What it costs when this fails: every round's ask of the Engine for what is
// new, nothing most of the time, joins the ledger to content and reads a
// row group of payloads to send none, the cost the Engine pays each round of
// every fleet.
func TestAnAskPastTheNewestLineJoinsNoPayload(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	n := fewLines + 5
	for i := range n {
		line := fmt.Sprintf(`{"project":"acme","machine":"box","action":"sent","at":"2026-01-02T03:04:05Z","reason":"line %d"}`, i)
		if err := w.RecordLine(t.Context(), "acme", []byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	got := chainOf(t, w)
	if len(got) != n || got[0].Reason != "line 0" || got[n-1].Reason != fmt.Sprintf("line %d", n-1) {
		t.Fatalf("the chain read whole: %d lines, want %d in order", len(got), n)
	}
	var whole, few bytes.Buffer
	if err := w.LedgerAfter(t.Context(), "box", 0, &whole); err != nil {
		t.Fatal(err)
	}
	if err := w.LedgerAfter(t.Context(), "box", uint64(n-3), &few); err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(whole.String(), "\n")
	if tail := strings.Join(lines[n-3:n], ""); few.String() != tail {
		t.Errorf("the last three lines read by digest:\n%s\nwant them as the join gave them:\n%s", few.String(), tail)
	}
	if _, err := w.s.db.ExecContext(t.Context(), `ALTER TABLE content RENAME TO content_gone`); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := w.LedgerAfter(t.Context(), "box", uint64(n), &b); err != nil || b.Len() != 0 {
		t.Errorf("an ask past the newest line with content gone: %v, %q; want it answered empty, reading no payload", err, b.String())
	}
	if err := w.LedgerAfter(t.Context(), "box", uint64(n-1), &b); err == nil || !strings.Contains(err.Error(), "payloads") {
		t.Errorf("an ask with a line to send, content gone: %v; want its payload read, and so refused", err)
	}
}
