package hourshare_test

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/hourshare"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestAWatchAndACallPastTheShareAreRefused: a watch is refused whatever
// the count, a call at or past the share is refused, one under it or with
// no bound goes ahead, and an unread count (below 0) refuses only a watch
// (#3586 Asks 3 and 4, R9).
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
		if got := hourshare.Of(c.call, c.used, c.share); got.Code != c.want || (got.Code != "") != (got.Why != "") {
			t.Errorf("Of(%+v, %d, %d) = %+v, want %q", c.call, c.used, c.share, got, c.want)
		}
	}
}
