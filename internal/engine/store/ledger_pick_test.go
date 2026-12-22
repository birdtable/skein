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
