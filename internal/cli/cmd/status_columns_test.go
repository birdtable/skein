package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
)

// status's line carries an agent's model, effort and account, and for a
// queued one the limit that holds it, which then leaves the line under
// it; what is not known is left out, never said empty.
//
// What it costs when this fails: a person opens the JSON to learn which
// account an agent runs on, or reads a queued agent's line without the
// number one file over that holds it.
func TestStatusLineSaysModelEffortAccountAndWhatHolds(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a       AgentStatus
		want    string
		details int
	}{
		{AgentStatus{State: "working", Account: "work", Model: "opus", Effort: "high"}, ", model opus, effort high, account work", 0},
		{AgentStatus{State: "queued", Why: "queued: skein.toml's cap 20 reached (20 running)", Model: "sonnet"},
			", model sonnet, held by skein.toml's cap 20 reached (20 running)", 0},
		{AgentStatus{State: "queued", Why: "queued until 14:10 (resets)"}, ", held by the account's limit until 14:10 (resets)", 0},
		{AgentStatus{State: "unknown", Why: "the session list is unread"}, "", 1},
		{AgentStatus{State: "queued"}, "", 0},
		{AgentStatus{CPU: &observe.CPUUsed{Seconds: 5400, Outside: 90, Window: 12 * time.Hour}}, ", cpu 1h30m0s, 1m30s outside a job in 12h", 0},
	} {
		if got := c.a.columns(); got != c.want {
			t.Errorf("columns of %+v = %q, want %q", c.a, got, c.want)
		}
		if got := len(c.a.details()); got != c.details {
			t.Errorf("details of %+v = %d lines, want %d", c.a, got, c.details)
		}
	}
}
