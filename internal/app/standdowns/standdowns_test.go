package standdowns_test

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/standdowns"
	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A stop's whole round through this package: asked, read back the same,
// not delivered until a hook tells it, refused with its time, and gone
// once cleared.
//
// What it costs when this fails: stop asks one request and the fleet's
// round reads another, so a stand-down is never seen delivered and the
// stop waits it out.
func TestAStopsRequestReadsBackThroughTheCommandsWay(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	now := time.Date(2026, 12, 16, 6, 0, 0, 0, time.UTC)
	r, err := standdowns.Ask(t.Context(), d, "acme", "builder-2", standdowns.Request{Session: "s-1", By: "operator", Asked: now})
	if err != nil {
		t.Fatal(err)
	}
	got, err := standdowns.Read(d, "acme", "builder-2")
	if err != nil || got.Nonce != r.Nonce || got.Session != "s-1" {
		t.Fatalf("read %+v, %v; asked %+v", got, err, r)
	}
	if standdowns.Delivered(d, "acme", "builder-2", r) {
		t.Error("delivered before any hook told it")
	}
	if tell, _ := marks.Deliver(d, "acme", "builder-2", "s-1", false); tell != marks.Tell {
		t.Fatal("the wake did not tell the asked session")
	}
	if !standdowns.Delivered(d, "acme", "builder-2", r) {
		t.Error("not delivered after the wake told it")
	}
	if err := standdowns.Refused(t.Context(), d, "acme", "builder-2", r); err != nil {
		t.Fatal(err)
	}
	if standdowns.RefusedAt(d, "acme", "builder-2", r).IsZero() {
		t.Error("a refusal with no time")
	}
	if err := standdowns.Clear(t.Context(), d, "acme", "builder-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := standdowns.Read(d, "acme", "builder-2"); !errors.Is(err, marks.ErrNone) {
		t.Errorf("read after clear: %v", err)
	}
}
