package edges

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/adapters/notice/fake"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The wrapped notices return what the bare ones return, a refused second
// row still spec.ErrNoticeExists, and append one edge event per request.
//
// What it costs when this fails: a round's notices the edges do not show,
// or a refused second row read as a failure, and a person told twice.
func TestWrapNotices(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	var got []spool.Event
	rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
	w, err := WrapNotices(fake.New(), rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	n := spec.Notice{Project: "acme", Ask: "builder-2|waiting", Channel: "inbox", To: "shop-lead", State: spec.NoticeHeld}
	if err := w.AddNotice(t.Context(), n); err != nil {
		t.Fatal(err)
	}
	if err := w.AddNotice(t.Context(), n); !errors.Is(err, spec.ErrNoticeExists) {
		t.Errorf("a second row: %v, want ErrNoticeExists", err)
	}
	n.State = spec.NoticeSent
	if err := w.PutNotice(t.Context(), n); err != nil {
		t.Fatal(err)
	}
	if open, err := w.OpenNotices(t.Context(), "acme"); err != nil || len(open) != 1 || open[0].State != spec.NoticeSent {
		t.Errorf("open %+v (%v), want the one row, sent", open, err)
	}
	kinds := make([]string, 0, len(got))
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if len(got) != 4 || kinds[3] != "skein.edge.engineclient.notices" {
		t.Errorf("events %v, want one per request", kinds)
	}
}
