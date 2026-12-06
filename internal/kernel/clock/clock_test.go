package clock

import (
	"testing"
	"time"
)

// A time a plan, a status or a log says is UTC with a Z, whatever zone the
// time carries or the machine is in, and a log's stamp carries the date.
//
// What it costs when this fails: a line copied into a ticket reads an hour
// off across a clock change, and two watch rounds a day apart read as one
// (#340).
func TestATimeIsSaidInUTCWithAZWhateverItsZone(t *testing.T) {
	east := time.FixedZone("east", 2*3600+30*60)
	west := time.FixedZone("west", -7*3600)
	// 00:26 on the 28th in the east is 21:56 on the 27th UTC
	at := time.Date(2026, 10, 28, 0, 26, 9, 0, east)
	for name, c := range map[string]struct{ got, want string }{
		"HM, east":    {HM(at), "21:56Z"},
		"HM, west":    {HM(at.In(west)), "21:56Z"},
		"HM, UTC":     {HM(at.UTC()), "21:56Z"},
		"Stamp, east": {Stamp(at), "2026-10-27T21:56:09Z"},
		"Stamp, west": {Stamp(at.In(west)), "2026-10-27T21:56:09Z"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", name, c.got, c.want)
		}
	}
}
