package hourshare_test

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/hourshare"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestAWatchAndACallPastTheShareAreRefused: a watch is refused whatever
// the count, a call at or past the share is refused, one under it or with
// no bound goes ahead, and an unread count (below 0) refuses only a watch
// (R9).
//
// What it costs when this fails: one agent's loop drains the quota every
// fleet shares, or the shim refuses an agent's normal work.
func TestAWatchAndACallPastTheShareAreRefused(t *testing.T) {
	t.Parallel()
	read, watch := spec.ForgeCall{API: spec.ForgeREST}, spec.ForgeCall{API: spec.ForgeGraphQL, Watch: true}
	for _, c := range []struct {
		call        spec.ForgeCall
		used, share int
		want        string
	}{
		{watch, 0, 500, hourshare.Poll},
		{watch, -1, 0, hourshare.Poll},
		{read, 500, 500, hourshare.Share},
		{read, 499, 500, ""},
		{read, 9000, 0, ""},
		{read, -1, 500, ""},
	} {
		if got := hourshare.Of(c.call, c.used, c.share, time.Time{}); got.Code != c.want || (got.Code != "") != (got.Why != "") {
			t.Errorf("Of(%+v, %d, %d) = %+v, want %q", c.call, c.used, c.share, got, c.want)
		}
	}
}

// A watch refused is told the command that waits for CI runs instead.
//
// What it costs when this fails: an agent refused gh run watch writes a loop
// of its own, which is no watch and spends the same calls.
func TestARefusedWatchIsToldWhatWaits(t *testing.T) {
	t.Parallel()
	got := hourshare.Of(spec.ForgeCall{API: spec.ForgeREST, Watch: true}, 0, 500, time.Time{})
	if !strings.Contains(got.Why, "skein ci wait <owner/repo> <run-id>") {
		t.Errorf("Why = %q", got.Why)
	}
}

// TestARefusalPastTheShareSaysWhenTheNextCallGoesThrough: the reason names
// the time, this machine's, and what to do until then.
//
// What it costs when this fails: a refused agent retries all hour, or gives up.
func TestARefusalPastTheShareSaysWhenTheNextCallGoesThrough(t *testing.T) {
	t.Parallel()
	next := time.Date(2026, 1, 2, 5, 12, 0, 0, time.Local)
	got := hourshare.Of(spec.ForgeCall{API: spec.ForgeREST}, 500, 500, next)
	if !strings.Contains(got.Why, "goes through at 05:12: wait until then, or ask your lead") {
		t.Errorf("Why = %q", got.Why)
	}
}
