package anchoring_test

import (
	"cmp"
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/anchor/receipts"
	"github.com/birdtable/skein/internal/adapters/anchor/tsa"
	"github.com/birdtable/skein/internal/adapters/anchor/tsa/testdata"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// record is a fleet's database in memory: the head it is told, and the rows
// put in it.
type record struct {
	head spec.Head
	rows []spec.AnchorRow
	fail error
}

func (r *record) AnchorState(context.Context, string) (spec.AnchorState, error) {
	s := spec.AnchorState{Head: r.head}
	if n := len(r.rows); n > 0 {
		s.Last = &r.rows[n-1]
	}
	return s, nil
}

func (r *record) PutAnchor(ctx context.Context, row spec.AnchorRow) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.fail != nil {
		return r.fail
	}
	r.rows = append(r.rows, row)
	return nil
}

// counting counts the heads handed to the anchor it wraps, which fails with
// err when that is set.
type counting struct {
	to    spec.Anchor
	asked int
	err   error
}

func (c *counting) Anchor(ctx context.Context, h spec.Head) (spec.Receipt, error) {
	c.asked++
	if c.err != nil {
		return spec.Receipt{}, c.err
	}
	if c.to == nil {
		return spec.Receipt{Head: h, Anchor: "counting"}, nil
	}
	return c.to.Anchor(ctx, h)
}

func (c *counting) Verify(context.Context, spec.Head, spec.Receipt) error { return nil }

func head(seq uint64) spec.Head {
	return spec.Head{Seq: seq, Hash: strings.Repeat("0", 63) + string(rune('0'+seq))}
}

// clock is a time a test moves.
type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

func start() *clock { return &clock{time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)} }

// Against a made-up time stamp service: one anchor, one failure that leaves
// a gap row with its reason, and one anchor after it. The receipt kept for
// each anchor checks offline.
//
// What it costs when this fails: a chain reads as anchored when nothing
// outside holds its head, or a service that was down once is never asked
// again.
func TestAnAnchorThenAGapThenAnAnchor(t *testing.T) {
	t.Parallel()
	ca, err := testdata.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	service := &testdata.Service{CA: ca, Mode: testdata.Grant}
	srv := httptest.NewServer(service)
	t.Cleanup(srv.Close)
	anchor, err := tsa.New(tsa.Config{URL: srv.URL, Client: srv.Client(), Roots: ca.Roots})
	if err != nil {
		t.Fatal(err)
	}
	folder, rec, c := receipts.Folder(isolate.TempDir(t)), &record{head: head(1)}, start()
	round := anchoring.Round{
		Machine: "box", Anchor: anchor, Kind: tsa.Kind, Every: time.Hour,
		Keep: folder.Keep, Record: rec, Now: c.now,
	}
	for i, mode := range []testdata.Mode{testdata.Grant, testdata.ServerError, testdata.Grant} {
		service.Mode = mode
		if i == 1 {
			rec.head = head(2)
		}
		if err := round.Run(t.Context()); err != nil {
			t.Fatalf("round %d: %v", i+1, err)
		}
		c.at = c.at.Add(time.Hour)
	}
	if len(rec.rows) != 3 {
		t.Fatalf("rows: %+v, want an anchor, a gap and an anchor", rec.rows)
	}
	gap := rec.rows[1]
	if gap.Receipt != "" || !strings.Contains(gap.Reason, string(tsa.HTTPStatus)) || gap.Head != head(2) {
		t.Errorf("the failed send's row is %+v, want a gap over line 2 that says %s", gap, tsa.HTTPStatus)
	}
	for _, i := range []int{0, 2} {
		row := rec.rows[i]
		if row.Reason != "" || row.Kind != tsa.Kind {
			t.Errorf("row %d is %+v, want a tsa receipt", i+1, row)
		}
		r, err := folder.Read(row.Receipt)
		if err != nil {
			t.Fatalf("row %d's receipt: %v", i+1, err)
		}
		if err := anchor.Verify(t.Context(), row.Head, r); err != nil {
			t.Errorf("row %d's receipt does not check: %v", i+1, err)
		}
	}
}

// A send is due when the cadence has passed since the newest row and there
// is something to say: a head not yet answered for, or a gap to fill. Each
// round tells when to run again: when that comes, or a cadence from now.
//
// What it costs when this fails: a quiet fleet asks the service every hour
// for the head it already holds, or a gap stays a gap until the next line.
func TestARoundAsksOnlyWhenDue(t *testing.T) {
	t.Parallel()
	down := errors.New("down")
	for name, tc := range map[string]struct {
		head  spec.Head
		last  *spec.AnchorRow
		asked int
		next  time.Duration // past now, a cadence unless set
	}{
		"an empty chain":                 {head: spec.Head{}},
		"the first line":                 {head: head(1), asked: 1},
		"a new head before its time":     {head: head(2), last: &spec.AnchorRow{Head: head(1), Receipt: "a"}, next: 59 * time.Minute},
		"a gap before its time":          {head: head(1), last: &spec.AnchorRow{Head: head(1), Reason: "down"}, next: 59 * time.Minute},
		"an answered head, unmoved":      {head: head(1), last: &spec.AnchorRow{Head: head(1), Receipt: "a", At: start().at.Add(-time.Hour)}},
		"a gap, its head unmoved":        {head: head(1), last: &spec.AnchorRow{Head: head(1), Reason: "down", At: start().at.Add(-time.Hour)}, asked: 1},
		"a new head once its time comes": {head: head(2), last: &spec.AnchorRow{Head: head(1), Receipt: "a", At: start().at.Add(-time.Hour)}, asked: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tc.last != nil && tc.last.At.IsZero() {
				tc.last.At = start().at.Add(-time.Minute)
			}
			rec := &record{head: tc.head}
			if tc.last != nil {
				rec.rows = []spec.AnchorRow{*tc.last}
			}
			a := &counting{err: down}
			round := anchoring.Round{Machine: "box", Anchor: a, Kind: "tsa", Every: time.Hour, Record: rec, Now: start().now}
			var next time.Duration
			round.Next = func(at time.Time) { next = at.Sub(start().at) }
			if err := round.Run(t.Context()); err != nil {
				t.Fatal(err)
			}
			if want := cmp.Or(tc.next, time.Hour); next != want {
				t.Errorf("runs again in %s, want %s", next, want)
			}
			if a.asked != tc.asked {
				t.Errorf("asked %d times, want %d", a.asked, tc.asked)
			}
		})
	}
}

// A roster that names no anchor reads nothing and asks nothing.
func TestNoAnchorMakesNoCall(t *testing.T) {
	t.Parallel()
	if err := (anchoring.Round{}).Run(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A round whose own time ran out on a slow anchor still writes the gap, and
// a receipt that could not be kept is a gap too. A row the record refuses is
// the round's error.
func TestAFailureIsStillARow(t *testing.T) {
	t.Parallel()
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	rec := &record{head: head(1)}
	round := anchoring.Round{
		Machine: "box", Anchor: &counting{}, Kind: "file", Every: time.Hour, Record: rec, Now: start().now,
		Keep: func(context.Context, spec.Receipt) (string, error) {
			return "", errors.New("the disk\nis full " + strings.Repeat("x", 400))
		},
	}
	if err := round.Run(ended); err != nil {
		t.Fatal(err)
	}
	if len(rec.rows) != 1 || !strings.HasPrefix(rec.rows[0].Reason, "the disk is full x") || len(rec.rows[0].Reason) > 300 {
		t.Fatalf("rows: %+v, want one gap with a reason of one line, cut", rec.rows)
	}
	full := &record{head: head(1), fail: errors.New("no room")}
	round.Record = full
	if err := round.Run(t.Context()); !errors.Is(err, full.fail) {
		t.Errorf("a row the record refuses: %v", err)
	}
}

// The anchor's timer comes due every past the newest row, a gap's or a
// receipt's for an older head; a chain never anchored is due now, and an
// empty one or a head already anchored waits on no time.
//
// What it costs when this fails: an idle fleet wakes for a chain that has
// not moved, or a moved one is never sent outside.
func TestTheAnchorsTimerComesDueWhenTheAnchorDoes(t *testing.T) {
	t.Parallel()
	at := start().at
	for name, c := range map[string]struct {
		state spec.AnchorState
		want  time.Time
		waits bool
	}{
		"empty":           {spec.AnchorState{}, time.Time{}, false},
		"never anchored":  {spec.AnchorState{Head: head(1)}, time.Time{}, true},
		"already held":    {spec.AnchorState{Head: head(1), Last: &spec.AnchorRow{At: at, Head: head(1), Receipt: "r"}}, time.Time{}, false},
		"the chain moved": {spec.AnchorState{Head: head(2), Last: &spec.AnchorRow{At: at, Head: head(1), Receipt: "r"}}, at.Add(time.Hour), true},
		"a gap":           {spec.AnchorState{Head: head(1), Last: &spec.AnchorRow{At: at, Head: head(1), Reason: "down"}}, at.Add(time.Hour), true},
	} {
		if got, waits := anchoring.Next(c.state, time.Hour); !got.Equal(c.want) || waits != c.waits {
			t.Errorf("%s: %s %v, want %s %v", name, got, waits, c.want, c.waits)
		}
	}
}
