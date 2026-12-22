package plan

import (
	"context"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The events that come within the gap are one wake, for their agents, each
// once; one of them that is no one agent's makes it the whole fleet's.
//
// What it costs when this fails: an agent whose event came second waits for
// the safety round, or a changed roster is read for one agent alone.
func TestEventsWithinTheGapWakeOneRoundForTheirAgents(t *testing.T) {
	t.Parallel()
	hub, builder := Event{Agent: "hub", Why: "hub closed"}, Event{Agent: "builder", Why: "builder closed"}
	for name, c := range map[string]struct {
		events []Event
		want   Wake
	}{
		"one":           {[]Event{hub}, Wake{Why: "hub closed", Agents: []string{"hub"}}},
		"two agents":    {[]Event{hub, builder, hub}, Wake{Why: "hub closed", Agents: []string{"hub", "builder"}}},
		"a fleet's too": {[]Event{hub, {Why: "changed: skein.toml"}, builder}, Wake{Why: "hub closed"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				wakes := make(chan Wake, 4)
				w := &Watcher{Gap: Gap, Every: func() time.Duration { return NoFloor },
					Triggers: []Trigger{func(ctx context.Context, ch chan<- Event) {
						for _, e := range c.events {
							send(ctx, ch, e)
						}
					}},
					Round: func(_ context.Context, w Wake) (Plan, error) { wakes <- w; return Plan{}, nil }}
				go w.Run(ctx)
				if first := <-wakes; len(first.Agents) != 0 {
					t.Fatalf("the first round is for %v, want the whole fleet", first.Agents)
				}
				pass(Gap)
				if got := <-wakes; !reflect.DeepEqual(got, c.want) {
					t.Errorf("woke for %+v, want %+v", got, c.want)
				}
			})
		})
	}
}

// Another fleet's end is no agent's of this fleet, though this fleet has
// one of its name: it wakes the whole fleet, whose queue waits on the room.
//
// What it costs when this fails: a start queued on the machine's room waits
// on, as the round reads an agent that did not move.
func TestAnotherFleetsEndIsNoAgentsOfThisFleet(t *testing.T) {
	t.Parallel()
	e, ok := wakes(spec.Moved{Project: "tidy", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerClosed}, "acme", func() bool { return true })
	if !ok || e.Agent != "" {
		t.Errorf("woke %v for %+v, want an event of no agent", ok, e)
	}
}
