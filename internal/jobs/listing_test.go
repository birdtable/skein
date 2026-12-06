package jobs

import (
	"testing"
	"time"
)

// #140: a job waiting for a busy slot says it is queued, its place, and
// whom it is behind, since when: never a refusal, and never blank.
//
// What it costs when this fails: an agent reads a held make verify as a
// denial, and gives up on the run, or runs it bare.
func TestAQueuedJobSaysItsPlaceAndWhoIsAhead(t *testing.T) {
	t.Parallel()
	east := time.FixedZone("east", 9*3600) // the holders' own zone: a line says UTC whatever it is
	at := func(h, m int) time.Time { return time.Date(2026, 10, 22, h, m, 0, 0, time.UTC).In(east) }
	e2e := Holder{Project: "acme", Agent: "e2e", Since: at(14, 2)}
	b2 := Holder{Project: "acme", Agent: "builder-2", Since: at(14, 5)}
	other := Holder{Project: "zeta", Agent: "hub", Since: at(13, 50)}
	for _, c := range []struct {
		held, ahead []Holder
		want        string
	}{
		{[]Holder{e2e}, nil, "heavy-test: queued 1st, behind e2e (started 14:02Z). It starts by itself when its turn comes"},
		{[]Holder{e2e}, []Holder{b2}, "heavy-test: queued 2nd, behind e2e (started 14:02Z), builder-2 (queued 14:05Z). It starts by itself when its turn comes"},
		{[]Holder{other}, nil, "heavy-test: queued 1st, behind zeta/hub (started 13:50Z). It starts by itself when its turn comes"},
		{nil, nil, "heavy-test: queued 1st, behind a holder that just let it go. It starts by itself when its turn comes"},
	} {
		if got := QueuedLine("heavy-test", "acme", c.held, c.ahead); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
}
