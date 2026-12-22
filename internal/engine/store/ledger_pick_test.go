//go:build cgo

package store

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A pick answers every line a whole read picks: nothing of it is left out at
// its since, whose nanoseconds the column does not keep.
func TestAPickedLedgerReadHoldsWhatAWholeReadPicks(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	chain(t, w, "acme", 9) // line i is written at 09:00:i.123456789, start, park and wake in turn
	at := func(sec int) time.Time { return time.Date(2026, 12, 7, 9, 0, sec, 123456789, time.UTC) }

	for name, pick := range map[string]spec.LedgerPick{
		"since a line's own time": {Since: at(4)},
		"an action":               {Actions: []string{"park"}},
		"two actions since":       {Since: at(4), Actions: []string{"park", "wake"}},
		"none at all":             {Since: at(30)},
	} {
		var out bytes.Buffer
		if err := w.LedgerPicked(t.Context(), "box", pick, &out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got, want []int64
		for one := range bytes.Lines(out.Bytes()) {
			var l ledger.Line
			if err := json.Unmarshal(one, &l); err != nil {
				t.Fatal(err)
			}
			got = append(got, l.Seq)
		}
		for i := int64(1); i <= 9; i++ {
			action := []string{"start", "park", "wake"}[(i-1)%3]
			if !at(int(i)).Before(pick.Since) && (len(pick.Actions) == 0 || slices.Contains(pick.Actions, action)) {
				want = append(want, i)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: lines %v, want %v", name, got, want)
		}
	}
}

// A pick answers a line a reader cannot read whatever was picked, one of a
// newer release's schema here: its time and action may be ones asked for.
//
// What it costs when this fails: a count of the picked lines is shown as
// whole while lines of the ledger were not read.
func TestAPickedLedgerReadHoldsTheLinesNoReaderCanRead(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	head := chain(t, w, "acme", 3)
	l, err := ledger.Seal(head.Hash, ledger.Line{
		Schema: ledger.Schema + 1, At: time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC),
		Project: "acme", Agent: "builder-2", Action: "newer", Machine: "box", Seq: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Append(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	pick := spec.LedgerPick{Since: time.Date(2026, 12, 7, 9, 0, 3, 0, time.UTC), Actions: []string{"wake"}}
	if err := w.LedgerPicked(t.Context(), "box", pick, &out); err != nil {
		t.Fatal(err)
	}
	var got []int64
	for one := range bytes.Lines(out.Bytes()) {
		var l ledger.Line
		if err := json.Unmarshal(one, &l); err != nil {
			t.Fatal(err)
		}
		got = append(got, l.Seq)
	}
	if !slices.Equal(got, []int64{3, 4}) {
		t.Errorf("lines %v, want the picked 3 and the unreadable 4", got)
	}
}
