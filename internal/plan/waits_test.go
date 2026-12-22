package plan

import (
	"testing"
	"time"
)

// A plan waits on a start it makes or holds back, and on an agent's own due
// time; a finding's due time tells someone and acts on no agent, and an
// agent the restart bound holds waits for a person.
//
// What it costs when this fails: the Engine stops by itself before a fallen
// agent's restart, or never stops, for a warning still to be told.
func TestWaitsIsWhatALaterRoundWouldDo(t *testing.T) {
	t.Parallel()
	due := Due{At: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC), Why: "hub reaches restart_after"}
	told := Plan{}
	told.AddDue(due)
	for name, c := range map[string]struct {
		p    Plan
		want string
	}{
		"nothing":           {Plan{Actions: []Action{{Do: Leave, Agent: "hub"}}}, ""},
		"a start":           {Plan{Actions: []Action{{Do: Resume, Agent: "hub"}}}, "hub is to start"},
		"a queued start":    {Plan{Actions: []Action{{Do: Queued, Agent: "hub"}}}, "hub is to start"},
		"a restart to come": {Plan{due: []Due{due}}, "hub reaches restart_after"},
		"a finding to tell": {told, ""},
		"held by its bound": {Plan{Actions: []Action{{Do: Leave, Agent: "hub", Bounded: true}}}, ""},
	} {
		if got := c.p.Waits(); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
