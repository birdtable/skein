//go:build cgo

package store

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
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

// A pick answers the lines a reader cannot read that it could have asked
// for, one of a newer release's schema here: with a time, every one since,
// whatever its action; with actions alone, those of these actions (R5).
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
	head := chain(t, w, "acme", 3) // start, park, wake at 09:00:01 to :03
	at := func(hour, sec int) time.Time { return time.Date(2026, 12, 7, hour, 0, sec, 0, time.UTC) }
	// 4 is since 09:00:02, 5 before it though appended after, 6 since and of a picked action
	for i, l := range []ledger.Line{{At: at(9, 10), Action: "newer"}, {At: at(8, 0), Action: "newer"}, {At: at(9, 11), Action: "wake"}} {
		l.Schema, l.Project, l.Agent, l.Machine, l.Seq = ledger.Schema+1, "acme", "builder-2", "box", int64(4+i)
		sealed, err := ledger.Seal(head.Hash, l)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(sealed)
		if err != nil {
			t.Fatal(err)
		}
		if head, err = w.Append(t.Context(), b); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		pick spec.LedgerPick
		want []int64
	}{
		"a time and an action": {spec.LedgerPick{Since: at(9, 2), Actions: []string{"wake"}}, []int64{3, 4, 6}},
		"a time":               {spec.LedgerPick{Since: at(9, 2)}, []int64{2, 3, 4, 6}},
		"an action":            {spec.LedgerPick{Actions: []string{"wake"}}, []int64{3, 6}},
		"a time past all":      {spec.LedgerPick{Since: at(10, 0)}, nil},
	} {
		var out bytes.Buffer
		if err := w.LedgerPicked(t.Context(), "box", c.pick, &out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []int64
		for one := range bytes.Lines(out.Bytes()) {
			var l ledger.Line
			if err := json.Unmarshal(one, &l); err != nil {
				t.Fatal(err)
			}
			got = append(got, l.Seq)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: lines %v, want %v", name, got, c.want)
		}
	}
}

// A pick of the last hour in a ledger of 100,000 rows goes through that
// hour's seqs alone: the rows counted, not timed.
//
// What it costs when this fails: every pick reads the whole history's
// payloads, most of a core for a fleet with a long one.
func TestAPickOfTheLastHourGoesThroughThatHourAlone(t *testing.T) {
	t.Parallel()
	w, now := longLedger(t, 100_000)
	f := filterOf(spec.LedgerPick{Since: now.Add(-time.Hour), Actions: []string{"park"}})
	ends, err := w.s.ledgerEnds(t.Context(), "box", 0, f)
	if err != nil {
		t.Fatal(err)
	}
	if want := []ledgerEnd{{machine: "box", after: 100_000 - 3600 - 1, seq: 100_000}}; !slices.Equal(ends, want) {
		t.Errorf("the pick goes through %+v, want %+v", ends, want)
	}
}

// BenchmarkAPickOfALongLedger is one pick on a ledger of 100,000 rows: of
// the last hour, and of an action over all of it.
func BenchmarkAPickOfALongLedger(b *testing.B) {
	w, now := longLedger(b, 100_000)
	for name, pick := range map[string]spec.LedgerPick{
		"last hour": {Since: now.Add(-time.Hour), Actions: []string{"park"}},
		"an action": {Actions: []string{"park"}},
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				var out bytes.Buffer
				if err := w.LedgerPicked(b.Context(), "box", pick, &out); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// longLedger is box's ledger of n lines a second apart, one in a hundred a
// park, and the last one's time. It is made in the database itself, its
// hashes no chain: a pick checks none.
func longLedger(tb testing.TB, n int) (*Writer, time.Time) {
	tb.Helper()
	w, err := OpenWriter(tb.Context(), "")
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = w.Close() })
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	for _, q := range []string{
		`CREATE TEMP TABLE made AS SELECT i, CASE WHEN i % 100 = 0 THEN 'park' ELSE 'watch' END AS action,` +
			` encode('{"machine":"box","schema":2,"seq":' || i || ',"reason":"' || repeat('r' || i || ' ', 40) || '"}') AS bytes FROM range(1, ` + strconv.Itoa(n+1) + `) t(i)`,
		`INSERT INTO content (digest, bytes) SELECT sha256(bytes), bytes FROM made`,
		`INSERT INTO ledger (machine, seq, "at", action, class, payload_digest, prev_hash, hash)` +
			` SELECT 'box', i, TIMESTAMPTZ '2026-12-07 09:00:00+00' - to_seconds(` + strconv.Itoa(n) + ` - i), action, 'full',` +
			` unhex(sha256(bytes)), unhex(sha256('prev')), unhex(sha256('box-' || i)) FROM made`,
	} {
		if _, err := w.s.db.ExecContext(tb.Context(), q); err != nil {
			tb.Fatal(err)
		}
	}
	return w, now
}
