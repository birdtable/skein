package edges

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubAnchor is an Anchor that answers what the test sets.
type stubAnchor struct{ err error }

func (s stubAnchor) Anchor(_ context.Context, h spec.Head) (spec.Receipt, error) {
	return spec.Receipt{Head: h, Anchor: "stub"}, s.err
}
func (s stubAnchor) Verify(context.Context, spec.Head, spec.Receipt) error { return s.err }

// The wrapped anchor returns what the adapter returns, a failure unchanged,
// and appends one edge event per send and none for a check.
//
// What it costs when this fails: a head goes outside and the edges don't
// show it.
func TestWrapAnchor(t *testing.T) { //nolint:paralleltest // serial: it takes the process's linked adapters
	freshLinks(t)
	boom := errors.New("the service answered 503")
	head := spec.Head{Seq: 3, Hash: "ab"}
	link := Link{Adapter: "anchor/tsa", Direction: "out, network", Protocol: "RFC 3161 over HTTP", R9: "open"}
	for _, want := range []error{nil, boom} {
		var got []spool.Event
		rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
		build := func() (spec.Anchor, error) { return stubAnchor{err: want}, nil }
		w, err := WrapAnchor(build, rec, link, "https://tsa.example.com/stamp")
		if err != nil {
			t.Fatal(err)
		}
		r, err := w.Anchor(t.Context(), head)
		if r.Head != head || !errors.Is(err, want) {
			t.Fatalf("Anchor returned %+v %v, want the head and %v", r, err, want)
		}
		_ = w.Verify(t.Context(), head, r) // the stub's: only the events are looked at
		if len(got) != 1 || got[0].Kind != "skein.edge.anchor/tsa.anchor" || edgeOf(t, got[0]).Target != "tsa.example.com" {
			t.Fatalf("events %+v, want the one send", got)
		}
	}
	if l := Linked(); len(l) != 1 || l[0] != link {
		t.Errorf("linked %+v, want the anchor once", l)
	}
}
