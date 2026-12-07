//go:build cgo

package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An anchors row names a head of the fleet's chain and holds a receipt or a
// reason: the store reads back the newest and every one, redacts a reason
// before it is written, and refuses any other row.
//
// What it costs when this fails: a row says a head was fixed outside that
// the chain never had, or a secret in a service's answer is kept for good.
func TestAnAnchorRowNamesAHeadOfTheChain(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	head := chain(t, w, "acme", 2)
	state, err := w.AnchorState(t.Context(), "box")
	if err != nil || state.Head != head || state.Last != nil {
		t.Fatalf("before any anchor: %+v, %v", state, err)
	}
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	got := spec.AnchorRow{Machine: "box", At: at, Head: head, Kind: "tsa", Receipt: "2-a.json"}
	gap := spec.AnchorRow{Machine: "box", At: at.Add(time.Hour), Head: head, Kind: "tsa", Reason: "answered " + secret}
	for _, row := range []spec.AnchorRow{got, gap} {
		if err := w.PutAnchor(t.Context(), row); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := w.Anchors(t.Context(), "box")
	if err != nil || len(rows) != 2 || rows[0] != got {
		t.Fatalf("rows: %+v, %v", rows, err)
	}
	if strings.Contains(rows[1].Reason, secret) || !strings.HasPrefix(rows[1].Reason, "answered ") {
		t.Errorf("the gap's reason was written as %q", rows[1].Reason)
	}
	state, err = w.AnchorState(t.Context(), "box")
	if err != nil || state.Last == nil || *state.Last != rows[1] {
		t.Errorf("the newest row: %+v, %v", state.Last, err)
	}
	other := spec.Head{Seq: head.Seq, Hash: strings.Repeat("0", 64)}
	for name, row := range map[string]spec.AnchorRow{
		"a head the chain does not hold": {Machine: "box", At: at, Head: other, Kind: "tsa", Receipt: "x"},
		"neither a receipt nor a reason": {Machine: "box", At: at, Head: head, Kind: "tsa"},
		"both":                           {Machine: "box", At: at, Head: head, Kind: "tsa", Receipt: "x", Reason: "y"},
		"a hash that is not hex":         {Machine: "box", At: at, Head: spec.Head{Seq: 1, Hash: "zz"}, Kind: "tsa", Receipt: "x"},
	} {
		if err := w.PutAnchor(t.Context(), row); !errors.Is(err, ErrRefusedAnchor) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.s.db.ExecContext(t.Context(),
		`INSERT INTO anchors (machine, anchored_at, seq, hash, anchor_kind) VALUES ('box', now(), 1, ''::BLOB, 'tsa')`); err == nil {
		t.Error("the table took a row with neither a receipt nor a reason")
	}
}
